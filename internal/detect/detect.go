// Package detect infers framework, runtime, and build settings from repository files.
package detect

import (
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Files is a snapshot of repository files keyed by slash-separated path.
type Files map[string][]byte

// Has reports whether a file exists.
func (f Files) Has(name string) bool { _, ok := f[name]; return ok }

// String returns file content as a string.
func (f Files) String(name string) string { return string(f[name]) }

// Detection is the result of framework detection.
type Detection struct {
	Framework      string   `json:"framework"`
	RuntimeKind    string   `json:"runtime_kind"`
	Confidence     string   `json:"confidence"`
	PackageManager string   `json:"package_manager"`
	NodeVersion    string   `json:"node_version"`
	InstallCommand string   `json:"install_command"`
	BuildCommand   string   `json:"build_command"`
	OutputDir      string   `json:"output_dir"`
	Warnings       []string `json:"warnings"`
}

type packageJSON struct {
	Name            string            `json:"name"`
	PackageManager  string            `json:"packageManager"`
	Engines         map[string]string `json:"engines"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func (p *packageJSON) hasDep(name string) bool {
	if _, ok := p.Dependencies[name]; ok {
		return true
	}
	_, ok := p.DevDependencies[name]
	return ok
}

// Options tweaks detection.
type Options struct {
	NodeVersionOverride string
}

// Detect inspects files and returns the best match. ok is false when unsupported.
func Detect(files Files, opt Options) (Detection, bool) {
	d := Detection{PackageManager: "npm", NodeVersion: "22", Confidence: "high"}

	// 1. Go
	if files.Has("go.mod") {
		d.Framework, d.RuntimeKind, d.OutputDir = "go", "binary", "app"
		d.InstallCommand, d.BuildCommand = "go mod download", `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o app .`
		d.PackageManager = ""
		d.NodeVersion = ""
		if n := goMainCount(files); n > 1 {
			d.Warnings = append(d.Warnings, "multiple main packages detected; building the repository root")
		}
		return d, true
	}

	var pkg *packageJSON
	if raw, ok := files["package.json"]; ok {
		var p packageJSON
		if err := json.Unmarshal(raw, &p); err == nil {
			pkg = &p
		} else {
			d.Warnings = append(d.Warnings, "package.json could not be parsed")
		}
	}

	if pkg != nil {
		d.PackageManager = packageManager(files, pkg)
		d.NodeVersion = nodeVersion(files, pkg, opt.NodeVersionOverride)
		d.InstallCommand = installCommand(d.PackageManager, files, pkg)
		d.BuildCommand = runBuild(d.PackageManager, pkg)

		switch {
		case pkg.hasDep("next"):
			d.Framework, d.RuntimeKind, d.OutputDir = "nextjs", "node", ".next/standalone"
			if !strings.Contains(files.String("next.config.js")+files.String("next.config.mjs")+files.String("next.config.ts"), "standalone") {
				d.Warnings = append(d.Warnings, "next.config does not set output: 'standalone'; the build script sets it automatically")
			}
			if pkg.hasDep("sharp") {
				d.Warnings = append(d.Warnings, "sharp is installed; next/image should work in standalone")
			}
		case pkg.hasDep("nuxt") || pkg.hasDep("nuxt3"):
			d.Framework, d.RuntimeKind, d.OutputDir = "nuxt", "node", ".output"
		case pkg.hasDep("vite"), pkg.hasDep("astro"), pkg.hasDep("react-scripts"), pkg.hasDep("@vue/cli-service"):
			d.Framework, d.RuntimeKind, d.OutputDir = "static", "static", staticOutput(files)
		default:
			return Detection{}, false
		}
		return d, true
	}

	// 5. Plain HTML
	if files.Has("index.html") {
		d.Framework, d.RuntimeKind, d.OutputDir = "static", "static", "."
		d.InstallCommand, d.BuildCommand = "", ""
		d.PackageManager = ""
		d.Confidence = "high"
		return d, true
	}
	return Detection{}, false
}

func packageManager(files Files, pkg *packageJSON) string {
	if pkg.PackageManager != "" {
		name := strings.SplitN(pkg.PackageManager, "@", 2)[0]
		switch name {
		case "pnpm", "yarn", "npm", "bun":
			return name
		}
	}
	switch {
	case files.Has("pnpm-lock.yaml"):
		return "pnpm"
	case files.Has("yarn.lock"):
		return "yarn"
	case files.Has("bun.lockb"), files.Has("bun.lock"):
		return "bun"
	default:
		return "npm"
	}
}

var majorRe = regexp.MustCompile(`(\d+)`)

func major(version string) string {
	if m := majorRe.FindStringSubmatch(version); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		if n >= 16 && n <= 30 {
			return strconv.Itoa(n)
		}
	}
	return ""
}

func nodeVersion(files Files, pkg *packageJSON, override string) string {
	if v := major(override); v != "" {
		return v
	}
	for _, name := range []string{".nvmrc", ".node-version"} {
		if raw, ok := files[name]; ok {
			if v := major(strings.TrimSpace(string(raw))); v != "" {
				return v
			}
		}
	}
	if pkg != nil {
		if v := major(pkg.Engines["node"]); v != "" {
			return v
		}
	}
	return "22"
}

func installCommand(pm string, files Files, pkg *packageJSON) string {
	hasLock := files.Has("package-lock.json") || files.Has("npm-shrinkwrap.json")
	switch pm {
	case "pnpm":
		return "pnpm install --frozen-lockfile"
	case "yarn":
		return "yarn install --frozen-lockfile"
	case "bun":
		return "bun install --frozen-lockfile"
	default:
		if hasLock {
			return "npm ci"
		}
		return "npm install"
	}
}

func runBuild(pm string, pkg *packageJSON) string {
	if pkg != nil && pkg.Scripts["build"] == "" {
		return ""
	}
	if pm == "npm" {
		return "npm run build"
	}
	return pm + " run build"
}

func staticOutput(files Files) string {
	for _, d := range []string{"dist", "build", "out", ".output/public"} {
		if files.Has(d + "/index.html") {
			return d
		}
	}
	return "dist"
}

func goMainCount(files Files) int {
	n := 0
	for name, raw := range files {
		if path.Base(name) != "main.go" {
			continue
		}
		if strings.Contains(string(raw), "package main") {
			n++
		}
	}
	return n
}
