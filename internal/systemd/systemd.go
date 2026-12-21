// Package systemd controls the BirdNET-Pi system services.
//
// It calls systemctl without sudo: birdnet-api.service sets NoNewPrivileges,
// which disables sudo. Permission comes from the polkit rule in
// deployment/birdnet-services.rules, which must list every service here.
package systemd

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

const (
	Recording       = "birdnet-recording.service"
	CustomRecording = "birdnet-custom-recording.service"
	Analysis        = "birdnet_analysis.service"
	Stats           = "birdnet_stats.service"
	ChartViewer     = "chart_viewer.service"
	Spectrogram     = "spectrogram_viewer.service"
	Livestream      = "livestream.service"
	WebTerminal     = "web_terminal.service"
	Icecast         = "icecast2.service"
)

// restartOrder lists what RestartAll restarts. The web terminal is left out so
// that open sessions survive.
var restartOrder = []string{
	ChartViewer, Spectrogram, Icecast, Livestream, Recording, CustomRecording, Analysis, Stats,
}

// Run performs a systemctl action, such as "restart", on a service.
func Run(ctx context.Context, action, service string) error {
	out, err := exec.CommandContext(ctx, "systemctl", "--no-ask-password", action, service).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s %s: %w: %s", action, service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// IsActive reports whether a service is running.
func IsActive(ctx context.Context, service string) bool {
	return exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", service).Run() == nil
}

// IsEnabled reports whether a service is set to start at boot.
func IsEnabled(ctx context.Context, service string) bool {
	return exec.CommandContext(ctx, "systemctl", "is-enabled", "--quiet", service).Run() == nil
}

// ActiveRecorder returns the recording service in use: the time-windowed one
// if it is enabled, otherwise the standard one. Only one should ever run,
// because they share the microphone.
func ActiveRecorder(ctx context.Context) string {
	if IsEnabled(ctx, CustomRecording) {
		return CustomRecording
	}
	return Recording
}

// RestartAll restarts every enabled service, continuing past failures.
// Services that are disabled or not installed are skipped.
func RestartAll(ctx context.Context) error {
	var failed []string
	for _, service := range restartOrder {
		if !IsEnabled(ctx, service) {
			continue
		}
		if err := Run(ctx, "restart", service); err != nil {
			failed = append(failed, err.Error())
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s", strings.Join(failed, "; "))
	}
	return nil
}
