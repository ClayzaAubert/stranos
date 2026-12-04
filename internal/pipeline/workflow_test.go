package pipeline

import (
	"strings"
	"testing"
)

func TestValidateBranch(t *testing.T) {
	cases := []struct {
		branch string
		ok     bool
	}{
		{"main", true},
		{"master", true},
		{"release/2025.01", true},
		{"feature/nested-name_ok", true},
		{"", false},
		{"-main", false},
		{"has space", false},
		{"a..b", false},
		{"a//b", false},
		{"trailing/", false},
		{"v1.0.", false},
		{"branch.lock", false},
		{"line\nbreak", false},
	}
	for _, tc := range cases {
		err := ValidateBranch(tc.branch)
		if (err == nil) != tc.ok {
			t.Errorf("ValidateBranch(%q) error = %v, want ok=%v", tc.branch, err, tc.ok)
		}
	}
}

func TestRenderWorkflow(t *testing.T) {
	out := string(RenderWorkflow(WorkflowParams{
		ProjectID: "01JABCDEFGHJKMNPQRSTVWXYZ", Branch: "main", Framework: "nextjs",
		NodeVersion: "22", PackageManager: "npm", APIURL: "https://dash.example.com",
		WorkflowRepo: "stranos-org/stranos-workflows",
		WorkflowFile: "build.yml", WorkflowVersion: "v1", TargetArch: "amd64",
		InstallCommand: "npm ci", BuildCommand: "npm run build", OutputDir: ".next/standalone",
	}))
	for _, want := range []string{
		"name: Stranos",
		`branches: [ "main" ]`,
		"uses: stranos-org/stranos-workflows/.github/workflows/build.yml@v1",
		`project_id: "01JABCDEFGHJKMNPQRSTVWXYZ"`,
		`api_url: "https://dash.example.com"`,
		`framework: "nextjs"`,
		`node_version: "22"`,
		`package_manager: "npm"`,
		`target_arch: "amd64"`,
		`install_command: "npm ci"`,
		`build_command: "npm run build"`,
		`output_dir: ".next/standalone"`,
		"workflow_dispatch:",
		"id-token: write",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered workflow missing %q\n%s", want, out)
		}
	}
}

func TestRenderWorkflowGuardsNewlines(t *testing.T) {
	out := string(RenderWorkflow(WorkflowParams{
		ProjectID: "01JABCDEFGHJKMNPQRSTVWXYZ", Branch: "main\nmalicious: true",
		WorkflowRepo: "org/repo", WorkflowFile: "build.yml", WorkflowVersion: "v1",
	}))
	if strings.Contains(out, "malicious") {
		t.Fatalf("newline injection reached output:\n%s", out)
	}
}
