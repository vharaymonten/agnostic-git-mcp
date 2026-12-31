// Package constant holds build-time and protocol constants.
package constant

// Version and Commit are set at build time with -ldflags "-X".
var (
	Version = "dev"
	Commit  = "none"
)

// ServerName is the MCP implementation name. Claude Code users register the server as
// "anvil", so tools appear as mcp__anvil__<tool>.
const ServerName = "anvil"

// ServerTitle is the display name MCP clients show.
const ServerTitle = "Anvil"

// LoginCommand signs the user in; error messages point to it.
const LoginCommand = ServerName + " login"
