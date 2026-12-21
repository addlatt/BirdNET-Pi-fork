package tasks

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/birdnet-pi/birdnet/internal/systemd"
)

// CoreServices lists the core BirdNET-Pi services.
var CoreServices = []string{
	systemd.Recording,
	systemd.CustomRecording,
	systemd.Analysis,
	systemd.ChartViewer,
	systemd.Spectrogram,
}

// RestartServicesTask restarts all BirdNET-Pi services.
// This replaces the restart_services.sh script.
type RestartServicesTask struct{}

// NewRestartServicesTask creates a new restart services task.
func NewRestartServicesTask() *RestartServicesTask {
	return &RestartServicesTask{}
}

func (t *RestartServicesTask) Name() string {
	return "restart_services"
}

func (t *RestartServicesTask) Description() string {
	return "Restarts all BirdNET-Pi services"
}

func (t *RestartServicesTask) DefaultSchedule() string {
	return "" // Manual only
}

func (t *RestartServicesTask) Timeout() time.Duration {
	return 5 * time.Minute
}

func (t *RestartServicesTask) Run(ctx context.Context) error {
	log.Println("Restart services: restarting enabled services")
	if err := systemd.RestartAll(ctx); err != nil {
		log.Printf("Restart services: warning - %v", err)
	}

	// Wait for analysis service to be running
	log.Println("Restart services: waiting for analysis service to start")
	for i := 0; i < 5; i++ {
		if systemd.IsActive(ctx, systemd.Analysis) {
			log.Println("Restart services: analysis service is running")
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}

	log.Println("Restart services: completed")
	return nil
}

// StopCoreServicesTask stops the core BirdNET-Pi services.
// This replaces the stop_core_services.sh script.
type StopCoreServicesTask struct{}

// NewStopCoreServicesTask creates a new stop core services task.
func NewStopCoreServicesTask() *StopCoreServicesTask {
	return &StopCoreServicesTask{}
}

func (t *StopCoreServicesTask) Name() string {
	return "stop_core_services"
}

func (t *StopCoreServicesTask) Description() string {
	return "Stops core BirdNET-Pi services (recording, analysis, viewers)"
}

func (t *StopCoreServicesTask) DefaultSchedule() string {
	return "" // Manual only
}

func (t *StopCoreServicesTask) Timeout() time.Duration {
	return 2 * time.Minute
}

func (t *StopCoreServicesTask) Run(ctx context.Context) error {
	log.Println("Stop core services: stopping services")

	for _, svc := range CoreServices {
		if !systemd.IsActive(ctx, svc) {
			continue
		}
		log.Printf("Stop core services: stopping %s", svc)
		if err := systemd.Run(ctx, "stop", svc); err != nil {
			log.Printf("Stop core services: warning - failed to stop %s: %v", svc, err)
		}
	}

	log.Println("Stop core services: completed")
	return nil
}

// ServiceController provides service control operations.
// This can be used directly by API handlers.
type ServiceController struct{}

// NewServiceController creates a new service controller.
func NewServiceController() *ServiceController {
	return &ServiceController{}
}

// RestartAll restarts all BirdNET-Pi services.
func (c *ServiceController) RestartAll(ctx context.Context) error {
	task := NewRestartServicesTask()
	return task.Run(ctx)
}

// StopCore stops the core BirdNET-Pi services.
func (c *ServiceController) StopCore(ctx context.Context) error {
	task := NewStopCoreServicesTask()
	return task.Run(ctx)
}

// Restart restarts a specific service.
func (c *ServiceController) Restart(ctx context.Context, serviceName string) error {
	if !isValidServiceName(serviceName) {
		return fmt.Errorf("invalid service name: %s", serviceName)
	}
	return systemd.Run(ctx, "restart", serviceName)
}

// Stop stops a specific service.
func (c *ServiceController) Stop(ctx context.Context, serviceName string) error {
	if !isValidServiceName(serviceName) {
		return fmt.Errorf("invalid service name: %s", serviceName)
	}
	return systemd.Run(ctx, "stop", serviceName)
}

// Start starts a specific service.
func (c *ServiceController) Start(ctx context.Context, serviceName string) error {
	if !isValidServiceName(serviceName) {
		return fmt.Errorf("invalid service name: %s", serviceName)
	}
	return systemd.Run(ctx, "start", serviceName)
}

// IsActive checks if a service is active.
func (c *ServiceController) IsActive(ctx context.Context, serviceName string) bool {
	return systemd.IsActive(ctx, serviceName)
}

func isValidServiceName(name string) bool {
	switch name {
	case systemd.Recording, systemd.CustomRecording, systemd.Analysis, systemd.Stats,
		systemd.ChartViewer, systemd.Spectrogram, systemd.Livestream,
		systemd.WebTerminal, systemd.Icecast:
		return true
	}
	return false
}
