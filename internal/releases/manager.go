package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pizduk/internal/core"
)

const (
	maxDownloadBytes   = 4 << 20
	defaultManifestURL = "https://github.com/psewdon1m/pizduk/releases/download/pizduk-current/pizduk-release-manifest.json"
)

type Installer struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

type Repository struct {
	URL  string `json:"url"`
	Ref  string `json:"ref"`
	Path string `json:"path"`
}

type Manifest struct {
	SchemaVersion int        `json:"schema_version"`
	Product       string     `json:"product"`
	Version       string     `json:"version"`
	Repository    Repository `json:"repository"`
	Installer     Installer  `json:"installer"`
}

type Manager struct {
	Client *http.Client
}

func NewManager() Manager {
	return Manager{Client: &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(request *http.Request, previous []*http.Request) error {
			if len(previous) >= 10 || (previous[0].URL.Scheme == "https" && request.URL.Scheme != "https") {
				return errors.New("release download redirect rejected")
			}
			return validateRemoteURL(request.URL.String())
		},
	}}
}

func ManifestURL(product string) string {
	if product != core.ProductName {
		return ""
	}
	if override := strings.TrimSpace(core.ProductEnv("MANIFEST_URL")); override != "" {
		return override
	}
	return defaultManifestURL
}

// Latest loads the Pizduk release manifest without downloading the installer.
func (m Manager) Latest(ctx context.Context) (Manifest, error) {
	return m.latest(ctx, ManifestURL(core.ProductName))
}

func (m Manager) latest(ctx context.Context, manifestURL string) (Manifest, error) {
	core.ReportProgress(ctx, core.Progress{Stage: "Fetch release manifest"})
	manifest, err := m.loadManifest(ctx, manifestURL)
	if err != nil {
		return Manifest{}, err
	}
	if manifest.Product != core.ProductName {
		return Manifest{}, fmt.Errorf("unsupported manifest product %q", manifest.Product)
	}
	return manifest, nil
}

func (m Manager) Execute(ctx context.Context, product, action string) (Manifest, string, error) {
	if product != core.ProductName {
		return Manifest{}, "", errors.New("Pizduk only manages its own release lifecycle")
	}
	manifestURL := ManifestURL(product)
	manifest, err := m.latest(ctx, manifestURL)
	if err != nil {
		return Manifest{}, "", err
	}
	core.ReportProgress(ctx, core.Progress{Stage: "Download and verify installer"})
	installerPath, cleanup, err := m.downloadVerified(ctx, manifestURL, manifest.Installer)
	if err != nil {
		return Manifest{}, "", err
	}
	defer cleanup()
	core.ReportProgress(ctx, core.Progress{Stage: "Install release"})
	output, err := runInstaller(ctx, installerPath, action)
	return manifest, output, err
}

func (m Manager) loadManifest(ctx context.Context, rawURL string) (Manifest, error) {
	if err := validateRemoteURL(rawURL); err != nil {
		return Manifest{}, err
	}
	body, err := m.download(ctx, rawURL)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("invalid release manifest: %w", err)
	}
	if manifest.SchemaVersion != 1 || manifest.Product == "" || manifest.Version == "" || manifest.Repository.URL == "" || manifest.Repository.Path == "" || manifest.Installer.URL == "" || manifest.Installer.SHA256 == "" {
		return Manifest{}, errors.New("release manifest is incomplete")
	}
	return manifest, nil
}

func (m Manager) downloadVerified(ctx context.Context, manifestURL string, installer Installer) (string, func(), error) {
	installerURL, err := resolveURL(manifestURL, installer.URL)
	if err != nil {
		return "", func() {}, err
	}
	if err := validateRemoteURL(installerURL); err != nil {
		return "", func() {}, err
	}
	body, err := m.download(ctx, installerURL)
	if err != nil {
		return "", func() {}, err
	}
	sum := sha256.Sum256(body)
	actual := hex.EncodeToString(sum[:])
	expected := strings.ToLower(strings.TrimPrefix(installer.SHA256, "sha256:"))
	if actual != expected {
		return "", func() {}, fmt.Errorf("installer checksum mismatch: expected %s, got %s", expected, actual)
	}
	file, err := os.CreateTemp("", "pizduk-installer-*.sh")
	if err != nil {
		return "", func() {}, err
	}
	path := file.Name()
	cleanup := func() { _ = os.Remove(path) }
	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	if err := os.Chmod(path, 0700); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

func (m Manager) download(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes))
}

func runInstaller(ctx context.Context, path, action string) (string, error) {
	cmd := exec.CommandContext(ctx, "bash", path, action)
	cmd.Env = append(os.Environ(), "PIZDUK_MANAGED_INSTALL=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(output)), fmt.Errorf("installer failed: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

func validateRemoteURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && (parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost" || parsed.Hostname() == "::1") {
		return nil
	}
	return errors.New("release URLs must use HTTPS")
}

func resolveURL(baseURL, ref string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	next, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(next).String(), nil
}

func LocalInstallerPath(product string) string {
	return filepath.Join("/usr/lib", product, "install.sh")
}
