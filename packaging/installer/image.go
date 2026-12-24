package installer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ImagePrepare removes generated secrets so a disk image can be cloned
// (§6.3, ENR03). It refuses while an enrolled identity is present unless
// the caller passes the explicit image-build flag. Binaries, units and the
// first-boot hook stay.
func ImagePrepare(ctx context.Context, env *Env, force bool) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	if _, err := imagePreflight(l, force); err != nil {
		return nil, err
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	// Check before writing even the lock metadata, then check again under
	// the shared lock so reenroll cannot retire another key during cleanup.
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	if _, err := imagePreflight(l, force); err != nil {
		return nil, err
	}
	if err := requireBootUnits(ctx, env); err != nil {
		return nil, err
	}
	// A unit that is still running after its stop could write a key, state
	// or NetBird file again after it was deleted, so image-prepare stops
	// there before it deletes anything.
	for i, unit := range stopOrder {
		if unit == UnitBaseline {
			if err := checkBootOwner(ctx, env); err != nil {
				return nil, err
			}
		}
		state, stopErr, queryErr := stopAndCheck(ctx, env.services(), unit)
		if queryErr != nil {
			return nil, imageRefusal("cannot confirm that %s stopped: %s; image-prepare did not delete any generated file or empty the machine ID", unit, unitWords(queryErr))
		}
		if unitRunning(state) {
			return nil, imageStillRunning(unit, state, stopErr, stopOrder[i+1:])
		}
	}
	if err := requireBootUnits(ctx, env); err != nil {
		return nil, err
	}
	// A final atomic write can be interrupted by the stop itself.
	recorded, err := imagePreflight(l, force)
	if err != nil {
		return nil, err
	}
	// A file that stays behind would be cloned with the disk, so each
	// deletion that fails stops image-prepare and names the file.
	for _, name := range identityNames {
		if err := deleteForImage(filepath.Join(l.IdentityDir, name), "node identity file"); err != nil {
			return nil, err
		}
	}
	for _, name := range append(append([]string{}, stateNamesBound...), "usage.db", "usage.db-wal", "usage.db-shm") {
		if err := deleteForImage(filepath.Join(l.StateDir, name), "node state file"); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{l.NetbirdLib, l.NetbirdEtc} {
		if err := clearForImage(dir, "NetBird state"); err != nil {
			return nil, err
		}
	}
	if err := removeSSHHostKeys(l.SSHDir); err != nil {
		return nil, err
	}
	if err := resetMachineID(l.MachineID); err != nil {
		return nil, err
	}
	if err := resetMachineIDIfRegular(l.DBusMachineID); err != nil {
		return nil, err
	}
	raw, err := marshalIndent(firstbootConfig{TokenFile: l.firstbootToken(), EnrollURL: recorded.EnrollURL})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(l.EtcDir, 0o755); err != nil {
		return nil, imageRefusal("cannot create the directory %s: %s", l.EtcDir, writeWords(err))
	}
	if err := os.WriteFile(l.firstbootFile(), raw, 0o644); err != nil {
		return nil, imageRefusal("cannot write the first-boot settings %s: %s", l.firstbootFile(), writeWords(err))
	}
	// A clone must not start the agent or netbird-up before enrollment.
	// netbird-up waits for setup.key and would hold the boot transaction
	// (§6.3). firstboot enables the member units after enroll.
	for _, unit := range requiredUnits {
		if unit == UnitFirstboot {
			if err := env.services().Enable(ctx, unit); err != nil {
				return nil, errf(ExitFailed, "failed", "enabling %s failed: %s; image-prepare removed the node's identity, but a clone of this disk does not enroll at its first boot until %s is enabled", unit, unitWords(err), unit)
			}
			continue
		}
		if err := disableUnit(ctx, env, unit); err != nil {
			return nil, imageRefusal("disabling %s failed: %s; a clone of this disk would start %s at its first boot before it enrolls", unit, unitWords(err), unit)
		}
	}
	return &Result{
		Status:  statusPrepared,
		Message: "image prepared; place a 0600 token at the first-boot path before the first boot",
	}, nil
}

// The image flag permits stripping the current identity only. Retired
// credentials and per-device tokens must be handled separately (§6.3–6.4).
func imagePreflight(l Layout, force bool) (firstbootConfig, error) {
	if err := requireNoReenrollment(l); err != nil {
		return firstbootConfig{}, err
	}
	if err := requireFinishedPreview(l); err != nil {
		return firstbootConfig{}, err
	}
	cfg, err := readFirstboot(l)
	if err != nil {
		return cfg, err
	}
	for _, path := range []string{l.firstbootToken(), cfg.TokenFile} {
		if _, err := os.Lstat(path); err == nil {
			return cfg, imageRefusal("remove the first-boot token %s or move it outside the image first", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return cfg, imageRefusal("cannot check the first-boot token %s: %s", path, fileWords(err))
		}
	}
	entries, err := os.ReadDir(l.RetiredDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return cfg, imageRefusal("cannot check the retired identities in %s: %s", l.RetiredDir, fileWords(err))
	}
	if len(entries) != 0 {
		return cfg, imageRefusal("remove the retired identities in %s or move them outside the image first", l.RetiredDir)
	}
	entries, err = os.ReadDir(l.IdentityDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return cfg, imageRefusal("cannot inspect %s for temporary identity files, restore access and retry", l.IdentityDir)
	}
	for _, entry := range entries {
		for _, name := range identityNames {
			if strings.HasPrefix(entry.Name(), "."+name+".tmp-") {
				return cfg, imageRefusal("an interrupted identity write remains in %s. Move the temporary identity files outside the image before retrying", l.IdentityDir)
			}
		}
	}
	if !force && (identityPresent(l) || fileExists(filepath.Join(l.IdentityDir, "key.pem"))) {
		return cfg, errf(ExitFailed, "identity_present", "refusing to strip an enrolled identity without --i-am-building-an-image")
	}
	return cfg, nil
}

// FirstBoot enrolls a prepared image once. An enrolled image with a
// pending marker resumes configuration and activation without a token.
func FirstBoot(ctx context.Context, env *Env) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	if err := verifyCurrentTree(ctx, l); err != nil {
		return nil, errf(ExitFailed, "failed", "%s", err)
	}
	if err := requireBootUnits(ctx, env); err != nil {
		return nil, err
	}
	activation := filepath.Join(l.VarDir, "firstboot.pending")
	pending, err := activationPending(activation)
	if err != nil {
		return nil, err
	}
	if err := requireNoReenrollment(l); err != nil {
		return nil, err
	}
	enrolled, err := enrollmentCommitted(ctx, l)
	if err != nil {
		return nil, err
	}
	if enrolled {
		if !pending {
			node, err := readNode(l)
			if err != nil {
				return nil, err
			}
			return &Result{Status: statusAlreadyEnrolled, IncarnationID: node.NodeIncarnationID}, nil
		}
	} else {
		if err := ensureMachineID(l); err != nil {
			return nil, err
		}
		cfg, err := readFirstboot(l)
		if err != nil {
			return nil, err
		}
		token := cfg.TokenFile
		if err := checkTokenFile(token, "first boot"); err != nil {
			return nil, err
		}
		if err := markFirstBootPending(activation); err != nil {
			return nil, err
		}
		if err := enrollAgent(ctx, env, l, token, cfg.EnrollURL); err != nil {
			return nil, errf(ExitFailed, "failed", "enrollment failed: %s; the token file %s was kept, so first boot tries again at the next boot or when %s is started again", enrollWords(err), token, UnitFirstboot)
		}
		_ = shredFile(token)
	}
	if err := refreshUpdaterIdentity(l); err != nil {
		return nil, err
	}
	_ = lk.Release()
	for _, unit := range requiredUnits {
		if unit == UnitFirstboot {
			continue
		}
		if err := env.services().Enable(ctx, unit); err != nil {
			return nil, errf(ExitFailed, "failed", "enabling %s failed: %s; the node enrolled, but first boot stopped before starting its services", unit, unitWords(err))
		}
	}
	for _, unit := range startOrder {
		if err := startUnit(ctx, env.services(), unit); err != nil {
			return nil, startRefusal(unit, "the node enrolled", err)
		}
	}
	node, err := readNode(l)
	if err != nil {
		return nil, err
	}
	if err := checkActivation(ctx, env.services()); err != nil {
		return nil, err
	}
	if err := clearActivation(activation); err != nil {
		return nil, err
	}
	return &Result{Status: statusEnrolled, IncarnationID: node.NodeIncarnationID}, nil
}

// NetbirdUp waits for the setup key file and execs `netbird up` with that
// path. The key is not passed as an argument value (§18.2).
func NetbirdUp(ctx context.Context, env *Env) error {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	raw, err := os.ReadFile(l.netbirdFile())
	if err != nil {
		return errf(ExitFailed, "failed", "cannot read the NetBird settings %s: %s", l.netbirdFile(), fileWords(err))
	}
	var cfg netbirdConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return errf(ExitFailed, "failed", "the NetBird settings %s are not valid JSON", l.netbirdFile())
	}
	if cfg.ManagementURL == "" {
		return errf(ExitFailed, "failed", "the NetBird settings %s have no management_url", l.netbirdFile())
	}
	key := filepath.Join(l.IdentityDir, "setup.key")
	wait, stop := context.WithTimeout(ctx, 60*time.Second)
	defer stop()
	for {
		if ctx.Err() != nil {
			return errf(ExitFailed, "failed", "the setup key file %s was not written before the wait was stopped", key)
		}
		if wait.Err() != nil {
			return errf(ExitFailed, "failed", "the setup key file %s was not written within 60 seconds; enrollment writes it", key)
		}
		if usageConflict(wait, l) {
			return errf(ExitFailed, "failed", "%s. %s", wrongUsageOwner, reenrollmentRecovery)
		}
		if st, err := os.Lstat(key); err == nil && st.Mode().IsRegular() {
			if wait.Err() != nil {
				continue
			}
			break
		}
		if bootstrapRefused(wait, l) {
			return errf(ExitFailed, "failed", "the enrolled identity cannot obtain a NetBird setup key. %s", reenrollmentRecovery)
		}
		select {
		case <-wait.Done():
		case <-time.After(200 * time.Millisecond):
		}
	}
	stop()
	client, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	err = env.run(client, "netbird", "up", "--daemon-addr", l.netbirdAddr(),
		"--setup-key-file", key,
		"--management-url", cfg.ManagementURL,
		"--interface-name", cfg.InterfaceName,
		"--disable-dns", "--disable-ipv6", "--disable-firewall",
		"--log-level", "warn", "--log-file", "console")
	if client.Err() != nil {
		return errf(ExitFailed, "failed", "NetBird did not connect within 60 seconds. Check the connection and retry systemctl start %s", UnitNetbirdUp)
	}
	return err
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func removeSSHHostKeys(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return imageRefusal("cannot read the SSH directory %s: %s", dir, fileWords(err))
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "ssh_host_") {
			if err := deleteForImage(filepath.Join(dir, e.Name()), "SSH host key"); err != nil {
				return err
			}
		}
	}
	return nil
}

func resetMachineID(path string) error {
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return imageRefusal("cannot check the machine ID file %s: %s", path, fileWords(err))
	}
	return emptyMachineID(path)
}

func resetMachineIDIfRegular(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return imageRefusal("cannot check the machine ID file %s: %s", path, fileWords(err))
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	return emptyMachineID(path)
}

// emptyMachineID truncates a machine ID file so systemd makes a new id at
// the clone's first boot.
func emptyMachineID(path string) error {
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return imageRefusal("cannot empty the machine ID file %s: %s", path, writeWords(err))
	}
	return nil
}

func ensureMachineID(l Layout) error {
	if err := writeMachineIDIfEmpty(l.MachineID); err != nil {
		return err
	}
	st, err := os.Lstat(l.DBusMachineID)
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	return writeMachineIDIfEmpty(l.DBusMachineID)
}

func writeMachineIDIfEmpty(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return firstBootRefusal("cannot read the machine ID file %s: %s", path, fileWords(err))
	}
	text := strings.TrimSpace(string(raw))
	if text != "" && text != "uninitialized" {
		return nil
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return firstBootRefusal("cannot make a new machine ID for %s: the system's random number source could not be read", path)
	}
	id := hex.EncodeToString(buf) + "\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return firstBootRefusal("cannot create the directory %s: %s", filepath.Dir(path), writeWords(err))
	}
	if err := os.WriteFile(path, []byte(id), 0o644); err != nil {
		return firstBootRefusal("cannot write a new machine ID to %s: %s", path, writeWords(err))
	}
	return nil
}
