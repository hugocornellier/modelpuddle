package main

import (
	"embed"
	"fmt"
	"strings"
)

const defaultChallengeKind = "webdev"

// Kind definitions own the differences between challenge formats. Image paths ending
// in / select a tree; * selects every release file relative to ImageSource.
type challengeKind struct {
	Name             string
	ValidNodeVersion func(string) bool
	RequiredPaths    []string
	BundleDirs       []string
	ImageSource      string
	ImageTarget      string
	ImagePaths       []string
	BaseImage        string
	Dockerfile       string
	PullBase         bool
	GradingScript    string
	CheckInvalidFix  func(gradingResult) error
	EditRoot         string // the one editable directory; empty means src/
}

var challengeKinds = []challengeKind{
	{
		Name:             "webdev",
		ValidNodeVersion: nodePin.MatchString,
		RequiredPaths:    []string{"repo/package.json", "repo/package-lock.json", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      "repo",
		ImageTarget:      "repo",
		ImagePaths:       []string{"*"},
		BaseImage:        "node:{node_version}-slim",
		Dockerfile:       "deploy/webdev.Dockerfile",
		PullBase:         false, // node:<version>-slim is pulled on the droplet beforehand: the grader unit has no network (AF_UNIX only).
		GradingScript:    gradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
	{
		Name:             "decompile",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"runner/puddle_report.py", "runner/image.bin", "runner/image.json", "runner/config.json", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{"runner"},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "runner/", "tests/public/"},
		BaseImage:        "modelpuddle-decompile-base:1",
		Dockerfile:       "deploy/decompile.Dockerfile",
		PullBase:         false, // Built locally from deploy/decompile-base.Dockerfile.
		GradingScript:    decompileGradingScript,
		CheckInvalidFix:  checkInvalidTranslation,
	},
	{
		Name:             "python",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-python-base:1",
		Dockerfile:       "deploy/python.Dockerfile",
		PullBase:         false,
		GradingScript:    pythonGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
	{
		Name:             "go",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-go-base:1",
		Dockerfile:       "deploy/go.Dockerfile",
		PullBase:         false,
		GradingScript:    goGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
	{
		Name:             "flutter",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"repo/pubspec.yaml", "repo/pubspec.lock", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-flutter-base:1",
		Dockerfile:       "deploy/flutter.Dockerfile",
		PullBase:         false,
		GradingScript:    flutterGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
		EditRoot:         "lib/", // Dart packages keep their code in lib/.
	},
	{
		Name:             "c",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"repo/Makefile", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-c-base:1",
		Dockerfile:       "deploy/c.Dockerfile",
		PullBase:         false,
		GradingScript:    cGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
	{
		Name:             "rust",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"repo/Cargo.toml", "repo/Cargo.lock", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-rust-base:1",
		Dockerfile:       "deploy/rust.Dockerfile",
		PullBase:         false,
		GradingScript:    rustGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
	{
		Name:             "ruby",
		ValidNodeVersion: func(version string) bool { return version == "" },
		RequiredPaths:    []string{"scripts/run-tests.sh", "tests/public", "secret/tests/grade"},
		BundleDirs:       []string{},
		ImageSource:      ".",
		ImageTarget:      "challenge",
		ImagePaths:       []string{"challenge.yaml", "description.md", "scripts/run-tests.sh", "repo/", "tests/public/"},
		BaseImage:        "modelpuddle-ruby-base:1",
		Dockerfile:       "deploy/ruby.Dockerfile",
		PullBase:         false,
		GradingScript:    rubyGradingScript,
		CheckInvalidFix:  checkSeparatingFix,
	},
}

func (k challengeKind) editRoot() string {
	if k.EditRoot == "" {
		return "src/"
	}
	return k.EditRoot
}

//go:embed deploy/*.Dockerfile
var gradingDockerfiles embed.FS

func lookupChallengeKind(name string) (challengeKind, error) {
	if name == "" {
		name = defaultChallengeKind
	}
	for _, kind := range challengeKinds {
		if kind.Name == name {
			return kind, nil
		}
	}
	return challengeKind{}, fmt.Errorf("unsupported challenge kind: %q", name)
}

func (k challengeKind) imageFiles(paths []string) []string {
	var selected []string
	for _, path := range paths {
		for _, allowed := range k.ImagePaths {
			if allowed == "*" || path == allowed || strings.HasSuffix(allowed, "/") && strings.HasPrefix(path, allowed) {
				selected = append(selected, path)
				break
			}
		}
	}
	return selected
}

func (k challengeKind) dockerfile(version string) (string, error) {
	body, err := gradingDockerfiles.ReadFile(k.Dockerfile)
	if err != nil {
		return "", err
	}
	base := strings.ReplaceAll(k.BaseImage, "{node_version}", version)
	return strings.ReplaceAll(string(body), "{base_image}", base), nil
}

func checkSeparatingFix(invalid gradingResult) error {
	if invalid.PublicPassed != invalid.PublicTotal || invalid.HiddenPassed == invalid.HiddenTotal {
		return fmt.Errorf("invalid fix did not separate public from hidden: public %d/%d hidden %d/%d", invalid.PublicPassed, invalid.PublicTotal, invalid.HiddenPassed, invalid.HiddenTotal)
	}
	return nil
}

func checkInvalidTranslation(invalid gradingResult) error {
	// Included tests compare every function with the original, so a wrong
	// translation must fail in both sets.
	if invalid.PublicPassed == invalid.PublicTotal || invalid.HiddenPassed == invalid.HiddenTotal {
		return fmt.Errorf("invalid translation passed: public %d/%d hidden %d/%d", invalid.PublicPassed, invalid.PublicTotal, invalid.HiddenPassed, invalid.HiddenTotal)
	}
	return nil
}
