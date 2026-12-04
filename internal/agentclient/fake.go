package agentclient

import (
	"context"
	"sync"
)

// Fake is an in-memory Agent for tests.
type Fake struct {
	mu          sync.Mutex
	Healthy     bool
	Provisioned map[string]ProvisionRequest
	Installed   []string
	Activated   []string
	Env         map[string]map[string]string
	Deleted     []string
	Node        []string
	Reloads     int
	Err         error
	ActivateFn  func(projectID string, req ActivateRequest) (*ActivateResponse, error)
}

// NewFake returns a fake agent.
func NewFake() *Fake {
	return &Fake{Healthy: true, Provisioned: map[string]ProvisionRequest{}, Env: map[string]map[string]string{}}
}

func (f *Fake) Health(ctx context.Context) (*HealthInfo, error) {
	return &HealthInfo{OK: f.Healthy, Version: "fake"}, f.Err
}

func (f *Fake) Provision(ctx context.Context, projectID string, req ProvisionRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Provisioned[projectID] = req
	return f.Err
}

func (f *Fake) InstallRelease(ctx context.Context, projectID, releaseID, stagingPath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Installed = append(f.Installed, releaseID)
	return f.Err
}

func (f *Fake) Activate(ctx context.Context, projectID string, req ActivateRequest) (*ActivateResponse, error) {
	f.mu.Lock()
	f.Activated = append(f.Activated, req.ReleaseID)
	fn := f.ActivateFn
	err := f.Err
	f.mu.Unlock()
	if fn != nil {
		return fn(projectID, req)
	}
	if err != nil {
		return nil, err
	}
	return &ActivateResponse{OK: true, Healthy: true}, nil
}

func (f *Fake) PutEnv(ctx context.Context, projectID string, vars map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Env[projectID] = vars
	return f.Err
}

func (f *Fake) Start(ctx context.Context, projectID string) error   { return f.Err }
func (f *Fake) Stop(ctx context.Context, projectID string) error    { return f.Err }
func (f *Fake) Restart(ctx context.Context, projectID string) error { return f.Err }

func (f *Fake) Status(ctx context.Context, projectID string) (*Status, error) {
	return &Status{ActiveState: "active", SubState: "running"}, f.Err
}

func (f *Fake) Logs(ctx context.Context, projectID string, lines int) (string, error) {
	return "", f.Err
}

func (f *Fake) DeleteProject(ctx context.Context, projectID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Deleted = append(f.Deleted, projectID)
	return f.Err
}

func (f *Fake) DeleteRelease(ctx context.Context, projectID, releaseID string) error {
	return f.Err
}

func (f *Fake) EnsureNode(ctx context.Context, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Node = append(f.Node, version)
	return f.Err
}

func (f *Fake) ReloadCaddy(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reloads++
	return f.Err
}
