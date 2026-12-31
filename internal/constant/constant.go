// Package constant holds build-time and protocol constants.
package constant

// Version and Commit are set at build time with -ldflags "-X".
var (
	Version = "dev"
	Commit  = "none"
)

// ServerName is the MCP implementation name. Claude Code users register the server as
// "agnostic-git", so tools appear as mcp__agnostic-git__<tool>.
const ServerName = "agnostic-git-mcp"

// ServerTitle is the display name MCP clients show.
const ServerTitle = "Agnostic Git"

// LoginCommand signs the user in; error messages point to it.
const LoginCommand = ServerName + " login"
