package challenge

import (
	"context"
	"fmt"
)

const defaultChallengeKind = "webdev"

type challengeKind struct {
	Name                    string
	ValidCatalogNodeVersion func(string) bool
	ValidReadyNodeVersion   func(string) bool
	BundleDirs              []string
	ReadyRuntime            func(Store, Challenge) (string, error)
	PrepareRuntime          func(Store, context.Context, Challenge, func(string)) (string, error)
	// PublicTestCommand records the frozen tools protocol. Every kind supplies
	// this wrapper; changing the protocol requires separate harness work.
	PublicTestCommand []string
}

// Order is part of the catalog request contract. Append new kinds here so
// released clients continue to request only the kinds compiled into them.
var challengeKinds []challengeKind

// Initialize after package variables: runtime preparation extracts archives, whose
// allowlist reads this registry too.
func init() {
	challengeKinds = []challengeKind{
		{
			Name:                    "webdev",
			ValidCatalogNodeVersion: safeVersion.MatchString,
			ValidReadyNodeVersion:   safeVersion.MatchString,
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyNodeRuntime,
			PrepareRuntime:          Store.prepareNodeRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "decompile",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			// Local Load has historically accepted any node_version for this kind.
			ValidReadyNodeVersion: func(string) bool { return true },
			BundleDirs:            []string{"runner"},
			ReadyRuntime:          Store.readyPythonRuntime,
			PrepareRuntime:        Store.preparePythonRuntime,
			PublicTestCommand:     []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "python",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyPythonStdRuntime,
			PrepareRuntime:          Store.preparePythonStdRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "go",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyGoStdRuntime,
			PrepareRuntime:          Store.prepareGoStdRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "flutter",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyFlutterStdRuntime,
			PrepareRuntime:          Store.prepareFlutterStdRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "c",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyCRuntime,
			PrepareRuntime:          Store.prepareCRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "rust",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyRustStdRuntime,
			PrepareRuntime:          Store.prepareRustStdRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
		{
			Name:                    "ruby",
			ValidCatalogNodeVersion: func(version string) bool { return version == "" },
			ValidReadyNodeVersion:   func(version string) bool { return version == "" },
			BundleDirs:              []string{},
			ReadyRuntime:            Store.readyRubyStdRuntime,
			PrepareRuntime:          Store.prepareRubyStdRuntime,
			PublicTestCommand:       []string{"scripts/run-tests.sh", "public", "<workspace>"},
		},
	}
}

func lookupChallengeKind(name string) (challengeKind, error) {
	if name == "" {
		name = defaultChallengeKind
	}
	for _, kind := range challengeKinds {
		if kind.Name == name {
			return kind, nil
		}
	}
	return challengeKind{}, fmt.Errorf("unsupported challenge kind %q", name)
}

func challengeKindNames() []string {
	names := make([]string, 0, len(challengeKinds))
	for _, kind := range challengeKinds {
		names = append(names, kind.Name)
	}
	return names
}
