package scenarios

import (
	"path/filepath"
	"testing"
)

func TestSSHPolicyChecksConditionalIncludes(t *testing.T) {
	for _, tc := range []struct {
		name, include        string
		password, connection bool
	}{
		{"global defaults", "PasswordAuthentication yes\n", false, false},
		{"conditional password", "Match User admin\nPasswordAuthentication=yes\n", true, false},
		{"conditional alias", "Match all\nChallengeResponseAuthentication yes\n", true, false},
		{"known user context", "Match Group sudo\nKbdInteractiveAuthentication no\nAuthorizedKeysFile .ssh/admin_keys\n", false, false},
		{"network context", "Match Address 192.0.2.0/24\nForceCommand internal-sftp\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, "sshd_config")
			writeFile(t, config, "Include conf.d/*.conf\nPasswordAuthentication yes\n")
			writeFile(t, filepath.Join(dir, "conf.d", "10-options.conf"), tc.include)
			policy, err := scanSSHPolicy(config, dir)
			if err != nil || policy.passwordOverride != tc.password || policy.connectionSpecific != tc.connection {
				t.Fatalf("policy = %+v, err = %v", policy, err)
			}
		})
	}
}
