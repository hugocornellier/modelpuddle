package account

import (
	"errors"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"unicode"
)

var ErrLinuxKeychain = errors.New("keychain support on Linux coming later")

// SecurityKeychain stores tokens as macOS generic passwords under service modelpuddle.
type SecurityKeychain struct{}

func (SecurityKeychain) Get(server string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", ErrLinuxKeychain
	}
	b, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", "modelpuddle", "-a", server, "-w").Output()
	if err != nil {
		return "", ErrNotSignedIn
	}
	return strings.TrimSpace(string(b)), nil
}

func (SecurityKeychain) Set(server, token string) error {
	if !safeSecurityWord(server) || !safeSecurityWord(token) {
		return errors.New("unsafe server or token for macOS Keychain")
	}
	if runtime.GOOS != "darwin" {
		return ErrLinuxKeychain
	}
	return setWithRunner(server, token, runSecurityInteractive)
}

func safeSecurityWord(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '\'' || r == '"' || r == '\\' {
			return false
		}
	}
	return true
}

type interactiveRunner func(args []string, input io.Reader) error

func runSecurityInteractive(args []string, input io.Reader) error {
	cmd := exec.Command("/usr/bin/security", args...)
	cmd.Stdin = input
	return cmd.Run()
}

func setWithRunner(server, token string, run interactiveRunner) error {
	if !safeSecurityWord(server) || !safeSecurityWord(token) {
		return errors.New("unsafe server or token for macOS Keychain")
	}
	input := strings.NewReader("add-generic-password -U -s modelpuddle -a " + server + " -w " + token + "\n")
	if err := run([]string{"-i"}, input); err != nil {
		return errors.New("macOS Keychain could not store the connection")
	}
	return nil
}

func (SecurityKeychain) Delete(server string) error {
	if runtime.GOOS != "darwin" {
		return ErrLinuxKeychain
	}
	if err := exec.Command("/usr/bin/security", "delete-generic-password", "-s", "modelpuddle", "-a", server).Run(); err != nil {
		return ErrNotSignedIn
	}
	return nil
}
