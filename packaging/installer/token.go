package installer

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// rejectTokenArgv refuses a token on the command line (§18.2). The value
// would be stored in shell history. Call this before flag parsing.
// RejectTokenArgv refuses a token on the command line (§18.2).
func RejectTokenArgv(args []string) error {
	for _, a := range args {
		if a == "--token" || a == "-token" || strings.HasPrefix(a, "--token=") || strings.HasPrefix(a, "-token=") {
			return errf(ExitUsage, "usage", "enrollment token must not be passed as an argument; put it in a mode 0600 file and give --token-file, or type it at the prompt")
		}
	}
	return nil
}

// checkTokenFile requires a regular file, not a symlink, mode 0600. from
// says where the path came from (a flag, the prompt or first boot), so the
// refusal can name it. The file's contents are never read or repeated.
func checkTokenFile(path, from string) error {
	if path == "" {
		return errf(ExitUsage, "usage", "%s is not set", from)
	}
	st, err := os.Lstat(path)
	if err != nil {
		return errf(ExitUsage, "usage", "cannot read the enrollment token file %s (%s): %s", path, from, fileWords(err))
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return errf(ExitUsage, "usage", "the enrollment token file %s (%s) is a symlink; give the file itself", path, from)
	}
	if st.IsDir() {
		return errf(ExitUsage, "usage", "the enrollment token file %s (%s) is a directory, not a file", path, from)
	}
	if !st.Mode().IsRegular() {
		return errf(ExitUsage, "usage", "the enrollment token file %s (%s) is not a regular file", path, from)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		return errf(ExitUsage, "usage", "the enrollment token file %s (%s) has mode %04o; it must be 0600 so that only its owner can read it", path, from, perm)
	}
	return nil
}

// shredFile overwrites the file with zeros, syncs, and removes it.
// A missing file is success. The contents are never logged (§6.1).
func shredFile(path string) error {
	return shredOriginal(path, nil)
}

// A successful agent normally removed the file itself. If it did not,
// check the actual descriptor against the file supplied to the agent.
func shredOriginal(path string, original os.FileInfo) error {
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if !st.Mode().IsRegular() || original != nil && (!os.SameFile(original, st) || st.Size() != original.Size() || st.ModTime() != original.ModTime()) {
		_ = f.Close()
		return os.ErrInvalid
	}
	if st.Size() > 0 {
		zeros := make([]byte, st.Size())
		if _, err := f.WriteAt(zeros, 0); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	atPath, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(atPath, st) {
		return os.ErrInvalid
	}
	return os.Remove(path)
}

// noTerminalWords refuses a prompt that has no terminal to type into.
const noTerminalWords = "--token-file is not set and there is no terminal to type the enrollment token into"

// promptToken reads one line from /dev/tty with echo off (§18.2).
// A pipe is refused. The caller writes the line to a 0600 file and shreds it.
func promptToken() (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errf(ExitUsage, "usage", "%s", noTerminalWords)
	}
	defer tty.Close()
	termios, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		return "", errf(ExitUsage, "usage", "%s", noTerminalWords)
	}
	old := *termios
	termios.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(int(tty.Fd()), unix.TCSETS, termios); err != nil {
		return "", errf(ExitUsage, "usage", "%s", noTerminalWords)
	}
	defer unix.IoctlSetTermios(int(tty.Fd()), unix.TCSETS, &old)
	if _, err := io.WriteString(tty, "enrollment token: "); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(tty).ReadString('\n')
	_, _ = io.WriteString(tty, "\n")
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errf(ExitUsage, "usage", "the enrollment token typed at the prompt is empty")
	}
	return line, nil
}

// writeTokenTemp stores a prompted token in a 0600 file under dir.
// A refusal names the folder, never the token.
func writeTokenTemp(dir, token string) (string, error) {
	refuse := func(err error) (string, error) {
		return "", stepRefusal(err, "cannot keep the enrollment token typed at the prompt in a private file in %s", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return refuse(err)
	}
	f, err := os.CreateTemp(dir, ".enroll-token-*")
	if err != nil {
		return refuse(err)
	}
	name := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return refuse(err)
	}
	if _, err := io.WriteString(f, token); err != nil {
		_ = f.Close()
		_ = shredFile(name)
		return refuse(err)
	}
	if err := f.Close(); err != nil {
		_ = shredFile(name)
		return refuse(err)
	}
	return name, nil
}
