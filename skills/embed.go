package skills

import "embed"

// FS embeds the repository's Agent Skill bundle so prebuilt binaries can
// print or install the matching skill offline via `xt-cli skill`.
//
//go:embed all:xuetang-cli
var FS embed.FS
