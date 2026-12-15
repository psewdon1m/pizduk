package scenarios

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"pizduk/internal/core"
	"pizduk/internal/releases"
)

func serviceStatus(ctx core.Context, _ core.Request, _ map[string]interface{}) core.Result {
	env := ctx.Env
	data := map[string]interface{}{
		"version": env.Version, "protocol_version": env.ProtocolVersion, "build": env.BuildID,
		"platform": runtime.GOOS + "/" + runtime.GOARCH,
		"data_dir": env.DataDir, "log_dir": env.LogDir, "config_dir": env.ConfigDir,
		"runtime_status": "ready",
		"update_status":  "unknown",
	}
	var issues []string
	for _, dir := range []string{env.DataDir, env.LogDir, env.ConfigDir} {
		info, err := os.Stat(dir)
		switch {
		case err != nil:
			issues = append(issues, err.Error())
		case !info.IsDir():
			issues = append(issues, dir+" is not a directory")
		}
	}
	if len(issues) != 0 {
		data["runtime_status"] = "degraded"
		data["runtime_issues"] = issues
	}

	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := checkServiceUpdate(check, env.Version, data); err != nil {
		// HTTP client errors include the entire URL, which may contain credentials.
		var requestError *url.Error
		if errors.As(err, &requestError) {
			err = requestError.Err
		}
		data["update_error"] = err.Error()
	}
	return success("Pizduk status collected", false, data)
}

func checkServiceUpdate(ctx context.Context, installed string, data map[string]interface{}) error {
	manifest, err := releases.NewManager().Latest(ctx)
	if err != nil {
		return err
	}
	latestVersion, err := releaseVersionParts(manifest.Version)
	if err != nil {
		return fmt.Errorf("release channel: %w", err)
	}
	data["latest_version"] = manifest.Version
	currentVersion, err := releaseVersionParts(installed)
	if err != nil {
		return fmt.Errorf("installed build: %w", err)
	}
	order := slices.Compare(currentVersion[:], latestVersion[:])
	data["update_available"] = order < 0
	switch {
	case order < 0:
		data["update_status"] = "available"
	case order == 0:
		data["update_status"] = "up_to_date"
	default:
		data["update_status"] = "ahead_of_channel"
	}
	return nil
}

func releaseVersionParts(version string) ([3]uint64, error) {
	var result [3]uint64
	parts := strings.Split(version, ".")
	if len(parts) != len(result) {
		return result, fmt.Errorf("invalid release version %q", version)
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return result, fmt.Errorf("invalid release version %q", version)
		}
		result[i] = n
	}
	return result, nil
}
