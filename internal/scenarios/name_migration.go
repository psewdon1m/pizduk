package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"pizduk/internal/core"
)

const (
	oldRoutingUnit = "sindri-xray-routing.service"
	oldDataRoot    = "/var/lib/sindri"
	newDataRoot    = "/var/lib/pizduk"
	oldCertbotPre  = "/etc/letsencrypt/renewal-hooks/pre/sindri-nginx"
	oldCertbotPost = "/etc/letsencrypt/renewal-hooks/post/sindri-nginx"
)

type nameMove struct {
	Old, New  string
	Directory bool
}

type nameEdit struct {
	Path          string
	Mode          os.FileMode
	UID, GID      int
	Before, After []byte
}

type nameMigration struct {
	Moves []nameMove
	Edits []nameEdit
	Xray  *xrayNameMigration
}

// MigrateName takes the same locks as the 1.4 updater before touching its state.
// The installed binary can retry after that process has written its final history entry.
func MigrateName(parent context.Context, env core.Environment, checkOnly bool) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return migrateLocalName(checkOnly)
	}
	ctx := core.Context{Context: parent, Env: env}
	moves := hostNameMoves(env)
	oldData, newData := hostPath(env, oldDataRoot), hostPath(env, newDataRoot)
	journal := hostPath(env, "/var/lib/.pizduk-name-migration.json")
	if checkOnly {
		if err := checkNameOverrides(); err != nil {
			return err
		}
	}
	if !namePathExists(journal) && !hasLegacyName(moves, env) {
		return nil
	}
	if checkOnly {
		if namePathExists(journal) {
			return nil // repair will first roll back the saved transaction
		}
		_, err := planNameMigration(ctx, moves)
		return err
	}
	lockPath := hostPath(env, "/run/lock/pizduk-name-migration.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0755); err != nil {
		return err
	}
	unlock, err := core.LockMigrationPath(lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	// A concurrent migration may have finished before we acquired this lock.
	if !namePathExists(journal) && !hasLegacyName(moves, env) {
		return nil
	}
	if namePathExists(hostPath(env, oldCertbotPre)) || namePathExists(hostPath(env, oldCertbotPost)) || namePathExists(journal) {
		release, err := lockCertbotMigration(hostPath(env, "/etc/letsencrypt"))
		if err != nil {
			return err
		}
		defer release()
	}
	dataDirs := []string{oldData, newData}
	if custom := customMigrationDataDir(env); custom != "" {
		dataDirs = append(dataDirs, custom)
	}
	for _, data := range dataDirs {
		if !namePathExists(data) || (data == newData && namePathExists(oldData)) {
			continue
		}
		if err := validateNameDirectory(data); err != nil {
			return err
		}
		for _, lock := range []string{"operation.lock", "history.lock"} {
			release, err := core.LockMigrationPath(filepath.Join(data, lock))
			if err != nil {
				return err
			}
			defer release()
		}
	}
	if namePathExists(journal) {
		body, err := readNameFile(journal)
		if err != nil {
			return err
		}
		var pending nameMigration
		if err := json.Unmarshal(body, &pending); err != nil {
			return err
		}
		if err := pending.rollback(ctx); err != nil {
			return fmt.Errorf("restore interrupted name migration: %w", err)
		}
		if err := os.Remove(journal); err != nil {
			return err
		}
	}
	plan, err := planNameMigration(ctx, moves)
	if err != nil {
		return err
	}
	if len(plan.Moves) == 0 && plan.Xray == nil {
		return nil
	}
	backup := filepath.Join(newData, "backups", "name-migration-1.5.0.json")
	if namePathExists(backup) {
		return fmt.Errorf("name migration backup already exists: %s", backup)
	}
	body, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(journal, body, 0600); err != nil {
		return err
	}
	if err := syncNameDirectory(filepath.Dir(journal)); err != nil {
		return err
	}
	if err := plan.apply(ctx); err != nil {
		rollbackErr := plan.rollback(ctx)
		if rollbackErr == nil {
			rollbackErr = os.Remove(journal)
		}
		return errors.Join(err, rollbackErr)
	}
	if err := os.MkdirAll(filepath.Dir(backup), 0750); err != nil {
		return err
	}
	if err := os.Rename(journal, backup); err != nil {
		return err
	}
	return errors.Join(syncNameDirectory(filepath.Dir(journal)), syncNameDirectory(filepath.Dir(backup)))
}

// Certbot locks its config directory with a POSIX file lock while hooks run.
func lockCertbotMigration(dir string) (func(), error) {
	if !namePathExists(dir) {
		return func() {}, nil
	}
	if err := validateNameDirectory(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, ".certbot.lock")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_SETLK, &lock); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil, fmt.Errorf("Certbot is running: %w", core.ErrMigrationBusy)
		}
		return nil, err
	}
	current, statErr := os.Lstat(path)
	opened, fileErr := file.Stat()
	if statErr != nil || fileErr != nil || !os.SameFile(current, opened) {
		_ = file.Close()
		return nil, core.ErrMigrationBusy
	}
	return func() { _ = file.Close() }, nil
}

func checkNameOverrides() error {
	for key, oldDefault := range map[string]string{
		"CONFIG_DIR": "/etc/sindri", "DATA_DIR": "/var/lib/sindri", "LOG_DIR": "/var/log/sindri", "HOST_ROOT": "/",
	} {
		old, current := os.Getenv("SINDRI_"+key), core.ProductEnv(key)
		if (key != "HOST_ROOT" && current == oldDefault) || (old != "" && old != oldDefault && current == "") {
			return fmt.Errorf("review the runtime override PIZDUK_%s before migration; use the new name for a custom directory", key)
		}
	}
	return nil
}

func hostNameMoves(env core.Environment) []nameMove {
	pairs := []nameMove{
		{"/etc/sindri", "/etc/pizduk", true},
		{oldDataRoot, newDataRoot, true},
		{"/var/log/sindri", "/var/log/pizduk", true},
		{"/etc/fail2ban/jail.d/90-sindri-sshd.local", fail2banJailPath, false},
		{"/etc/systemd/journald.conf.d/90-sindri-limits.conf", "/etc/systemd/journald.conf.d/90-pizduk-limits.conf", false},
		{"/etc/nginx/conf.d/sindri-cloudflare-real-ip.conf", nginxCloudflareIP, false},
		{oldCertbotPre, nginxCertbotPre, false},
		{oldCertbotPost, nginxCertbotPost, false},
	}
	for index := range pairs {
		pairs[index].Old = hostPath(env, pairs[index].Old)
		pairs[index].New = hostPath(env, pairs[index].New)
	}
	return pairs
}

func customMigrationDataDir(env core.Environment) string {
	if custom := core.ProductEnv("DATA_DIR"); custom != "" && custom != oldDataRoot && custom != newDataRoot &&
		filepath.Clean(env.DataDir) != hostPath(env, oldDataRoot) && filepath.Clean(env.DataDir) != hostPath(env, newDataRoot) {
		return env.DataDir
	}
	return ""
}

func hasLegacyName(moves []nameMove, env core.Environment) bool {
	for _, move := range moves {
		if namePathExists(move.Old) {
			return true
		}
	}
	return namePathExists(hostPath(env, oldRoutingServicePath)) || namePathExists(hostPath(env, oldRoutingScriptPath))
}

func planNameMigration(ctx core.Context, pairs []nameMove) (nameMigration, error) {
	plan := nameMigration{}
	for _, move := range pairs {
		if !namePathExists(move.Old) {
			continue
		}
		if err := checkNameMove(move); err != nil {
			return plan, err
		}
		plan.Moves = append(plan.Moves, move)
	}
	if namePathExists(hostPath(ctx.Env, "/run/sindri-nginx-certbot-was-running")) {
		return plan, errors.New("wait for the current Certbot renewal before upgrading")
	}
	for _, move := range plan.Moves {
		if move.Directory {
			continue
		}
		if err := plan.edit(move.Old, func(body []byte) ([]byte, error) {
			return []byte(strings.NewReplacer("/run/sindri-nginx-certbot-was-running", "/run/pizduk-nginx-certbot-was-running", "Managed by Sindri", "Managed by Pizduk").Replace(string(body))), nil
		}); err != nil {
			return plan, err
		}
	}
	var err error
	plan.Xray, err = planXrayNameMigration(ctx)
	if err != nil {
		return plan, err
	}
	if plan.Xray != nil {
		if err := plan.edit(hostPath(ctx.Env, oldXrayMarkerPath), func(body []byte) ([]byte, error) {
			return []byte("{\n  \"schema\": 1,\n  \"owner\": \"pizduk\"\n}\n"), nil
		}); err != nil {
			return plan, err
		}
	}
	dataDirs := []string{hostPath(ctx.Env, oldDataRoot)}
	if custom := customMigrationDataDir(ctx.Env); custom != "" {
		dataDirs = append(dataDirs, custom)
	}
	for _, dataDir := range dataDirs {
		if err := plan.edit(filepath.Join(dataDir, "managed-resources.json"), func(body []byte) ([]byte, error) {
			var resources managedResources
			if err := json.Unmarshal(body, &resources); err != nil {
				return nil, err
			}
			for i, path := range resources.Files {
				resources.Files[i] = plan.relocate(path)
			}
			if plan.Xray != nil {
				for i, name := range resources.Users {
					if name == oldXrayUser {
						resources.Users[i] = xrayServiceUser
					}
				}
				for i, name := range resources.Services {
					if name == oldRoutingUnit {
						resources.Services[i] = xrayRoutingServiceName
					}
				}
			}
			return encodeNameValue(resources)
		}); err != nil {
			return plan, err
		}
		if err := plan.edit(filepath.Join(dataDir, "recovery", "active.json"), func(body []byte) ([]byte, error) {
			var pointer recoveryPointer
			if err := json.Unmarshal(body, &pointer); err != nil {
				return nil, err
			}
			pointer.BundlePath = plan.relocate(pointer.BundlePath)
			return encodeNameValue(pointer)
		}); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func encodeNameValue(value interface{}) ([]byte, error) {
	body, err := json.MarshalIndent(value, "", "  ")
	return append(body, '\n'), err
}

func (plan nameMigration) relocate(path string) string {
	if plan.Xray != nil {
		switch path {
		case plan.Xray.Route.Path:
			return plan.Xray.NewRoute
		case plan.Xray.Script.Path:
			return plan.Xray.NewScript
		}
	}
	for _, move := range plan.Moves {
		if path == move.Old || (move.Directory && strings.HasPrefix(path, move.Old+string(filepath.Separator))) {
			return move.New + strings.TrimPrefix(path, move.Old)
		}
	}
	return path
}

func (plan *nameMigration) edit(path string, replace func([]byte) ([]byte, error)) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	body, err := readNameFile(path)
	if err != nil {
		return err
	}
	after, err := replace(body)
	if err != nil {
		return fmt.Errorf("migrate %s: %w", path, err)
	}
	if string(body) != string(after) {
		owner := info.Sys().(*syscall.Stat_t)
		plan.Edits = append(plan.Edits, nameEdit{Path: path, Mode: info.Mode().Perm(), UID: int(owner.Uid), GID: int(owner.Gid), Before: body, After: after})
	}
	return nil
}

func (plan nameMigration) apply(ctx core.Context) error {
	if plan.Xray != nil {
		if err := plan.Xray.apply(ctx); err != nil {
			return err
		}
	}
	for _, edit := range plan.Edits {
		if err := edit.write(edit.After); err != nil {
			return err
		}
	}
	for _, move := range plan.Moves {
		if err := os.Rename(move.Old, move.New); err != nil {
			return err
		}
		if err := syncNameDirectory(filepath.Dir(move.New)); err != nil {
			return err
		}
	}
	return nil
}

func (plan nameMigration) rollback(ctx core.Context) error {
	var result error
	for i := len(plan.Moves) - 1; i >= 0; i-- {
		move := plan.Moves[i]
		if !namePathExists(move.Old) && namePathExists(move.New) {
			result = errors.Join(result, os.Rename(move.New, move.Old))
		}
	}
	for _, edit := range plan.Edits {
		if namePathExists(edit.Path) {
			result = errors.Join(result, edit.write(edit.Before))
		}
	}
	if plan.Xray != nil {
		result = errors.Join(result, plan.Xray.rollback(ctx))
	}
	return result
}

func (edit nameEdit) write(body []byte) error {
	if err := atomicWrite(edit.Path, body, edit.Mode); err != nil {
		return err
	}
	return os.Chown(edit.Path, edit.UID, edit.GID)
}

func syncNameDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func migrateLocalName(checkOnly bool) error {
	if !namePathExists(".sindri") {
		return nil
	}
	move := nameMove{".sindri", ".pizduk", true}
	if err := checkNameMove(move); err != nil || checkOnly {
		if os.IsNotExist(err) && !namePathExists(move.Old) {
			return nil
		}
		return err
	}
	if !namePathExists(filepath.Join(move.Old, "lib")) {
		return os.Rename(move.Old, move.New)
	}
	unlock, err := core.LockMigrationPath(filepath.Join(move.Old, "lib", "operation.lock"))
	if err != nil {
		if os.IsNotExist(err) && !namePathExists(move.Old) {
			return nil
		}
		return err
	}
	defer unlock()
	historyUnlock, err := core.LockMigrationPath(filepath.Join(move.Old, "lib", "history.lock"))
	if err != nil {
		return err
	}
	defer historyUnlock()
	return os.Rename(move.Old, move.New)
}

func namePathExists(path string) bool {
	_, err := os.Lstat(path)
	return !os.IsNotExist(err)
}

func validateNameDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a real directory for migration: %s", path)
	}
	return nil
}

func checkNameMove(move nameMove) error {
	info, err := os.Lstat(move.Old)
	if err != nil {
		return err
	}
	if (move.Directory && !info.IsDir()) || (!move.Directory && !info.Mode().IsRegular()) {
		return fmt.Errorf("unexpected legacy path type: %s", move.Old)
	}
	if !namePathExists(move.New) {
		return nil
	}
	if move.Directory && validateNameDirectory(move.New) == nil {
		items, err := os.ReadDir(move.New)
		if err == nil && len(items) == 0 {
			return nil
		}
	}
	return fmt.Errorf("migration destination already exists: %s", move.New)
}

func readNameFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil, fmt.Errorf("unexpected file for migration: %s", path)
	}
	return os.ReadFile(path)
}
