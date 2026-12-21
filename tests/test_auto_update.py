"""Runs scripts/config/auto_update.sh against a scratch repo with stubbed tools."""
import os
import subprocess
from pathlib import Path

import pytest

SCRIPT = Path(__file__).resolve().parents[1] / 'scripts/config/auto_update.sh'

STUBS = {
    # Copies the "source" to the output so tests can see which version was built
    'go': '''while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
[ ! -e "$STATE/go_fails" ] || exit 1
cat cmd/version > "$out"''',
    'npm': '''[ "$1" = run ] || exit 0
[ ! -e "$STATE/npm_fails" ] || exit 1
mkdir -p dist.new; cat version > dist.new/index.html''',
    'sudo': 'shift; exec "$@"',
    'systemctl': '''echo "$*" >> "$STATE/systemctl"
case "$1" in
  is-enabled) [ "$3" = birdnet-recording ] ;;
  show) if [ -e "$STATE/crashloop" ]; then date +%N; else echo 42; fi ;;
esac''',
    'curl': '! grep -q bad bin/birdnet-server',
    'sleep': 'exit 0',
}


def git(cwd, *args):
    subprocess.run(['git', '-c', 'user.name=t', '-c', 'user.email=t@example.com', *args],
                   cwd=cwd, check=True, capture_output=True)


class Env:
    def __init__(self, tmp):
        self.upstream, self.pi, self.state = tmp / 'upstream', tmp / 'pi', tmp / 'state'
        self.stubs = tmp / 'stubs'
        for d in (self.upstream, self.state, self.stubs):
            d.mkdir()
        for name, body in STUBS.items():
            path = self.stubs / name
            path.write_text(f'#!/usr/bin/env bash\n{body}\n')
            path.chmod(0o755)
        git(self.upstream, 'init', '-b', 'main')
        for f in ('internal/x', 'go.mod', 'go.sum'):
            path = self.upstream / f
            path.parent.mkdir(exist_ok=True)
            path.write_text('x')
        self.push('v1')
        git(tmp, 'clone', str(self.upstream), str(self.pi))

    def push(self, version, parts=('cmd', 'web')):
        for part in parts:
            (self.upstream / part).mkdir(exist_ok=True)
            (self.upstream / part / 'version').write_text(version)
        git(self.upstream, 'add', '.')
        git(self.upstream, 'commit', '-m', version)

    def run(self):
        (self.state / 'systemctl').write_text('')
        env = {**os.environ, 'PATH': f'{self.stubs}:{os.environ["PATH"]}', 'STATE': str(self.state),
               'BIRDNET_DIR': str(self.pi), 'BIRDNET_SETTLE': '2', 'BIRDNET_RETRY_DELAY': '0'}
        return subprocess.run([str(SCRIPT)], env=env, capture_output=True, text=True, timeout=30)

    def deployed(self):
        return tuple((self.pi / p).read_text() for p in
                     ('bin/birdnet-server', 'bin/birdnet-recording', 'web/dist/index.html'))

    def restarts(self):
        lines = (self.state / 'systemctl').read_text().splitlines()
        return [line.split()[1] for line in lines if line.startswith('restart')]


@pytest.fixture
def env(tmp_path):
    e = Env(tmp_path)
    result = e.run()
    assert result.returncode == 0, result.stdout + result.stderr
    assert e.deployed() == ('v1', 'v1', 'v1')
    return e


def test_pulls_and_rebuilds(env):
    env.push('v2')
    assert env.run().returncode == 0
    assert env.deployed() == ('v2', 'v2', 'v2')
    assert env.restarts() == ['birdnet-api', 'birdnet_analysis', 'birdnet-recording']


def test_unchanged_code_is_not_rebuilt(env):
    result = env.run()
    assert result.returncode == 0
    assert 'building' not in result.stdout
    # The retired birdnet_recording unit must never be started
    assert env.restarts() == ['birdnet_analysis', 'birdnet-recording']


def test_web_only_change_leaves_binaries(env):
    env.push('v2', parts=('web',))
    assert env.run().returncode == 0
    assert env.deployed() == ('v1', 'v1', 'v2')
    assert 'birdnet-api' not in env.restarts()


def test_failed_build_keeps_old_version_and_retries(env):
    env.push('v2')
    for flag in ('go_fails', 'npm_fails'):
        (env.state / flag).touch()
    assert env.run().returncode == 1
    assert env.deployed() == ('v1', 'v1', 'v1')
    for flag in ('go_fails', 'npm_fails'):
        (env.state / flag).unlink()
    assert env.run().returncode == 0
    assert env.deployed() == ('v2', 'v2', 'v2')


def test_unhealthy_server_is_rolled_back(env):
    env.push('bad')
    assert env.run().returncode == 1
    assert env.deployed()[0] == 'v1'
    assert env.restarts().count('birdnet-api') == 2


def test_crashing_recorder_is_rolled_back(env):
    env.push('v2')
    (env.state / 'crashloop').touch()
    assert env.run().returncode == 1
    assert env.deployed()[1] == 'v1'


def test_diverged_branch_is_left_alone(env):
    (env.pi / 'cmd/version').write_text('local')
    git(env.pi, 'commit', '-am', 'local')
    env.push('v2')
    result = env.run()
    assert result.returncode == 1
    assert 'cannot fast-forward' in result.stdout
    assert (env.pi / 'cmd/version').read_text() == 'local'
