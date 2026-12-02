package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewPaths(t *testing.T) {
	paths := NewPaths("/cfg")
	assert.Equal(t, Paths{
		Root:           "/cfg",
		ConfigFile:     "/cfg/config.toml",
		Cache:          "/cfg/cache",
		Workspaces:     "/cfg/workspaces",
		State:          "/cfg/state",
		Reviews:        "/cfg/reviews",
		ReviewProfiles: "/cfg/review/profiles",
		Loops:          "/cfg/loops",
		MachineRoles:   "/cfg/machine/roles",
		Environments:   "/cfg/environments",
		Environment:    "/cfg/environment",
		Artifacts:      "/cfg/artifacts",
		Wiki:           "/cfg/wiki",
	}, paths)
}
