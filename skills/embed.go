// Package skills holds the skills for AI agents, so that the planus binary
// can install them without the repository.
package skills

import "embed"

// Files has one folder for each skill, with its SKILL.md.
//
//go:embed planus-*
var Files embed.FS
