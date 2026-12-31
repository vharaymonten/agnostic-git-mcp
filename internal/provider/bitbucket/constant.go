package bitbucket

import (
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

// repoFormat names the parts of a full repository name.
const repoFormat = "workspace/repo"

// Client limits.
const (
	maxResponseBytes = 20 << 20
	maxRetries       = 2
	maxRetryWait     = 10 * time.Second
	maxLoggedBody    = 500  // bytes of an error body kept for logs
	maxActivityBody  = 200  // bytes of a comment shown in the activity list
	binarySniffBytes = 8000 // bytes checked to tell binary from text, as git does
	findFilesDepth   = 20   // directory levels FindFiles descends
)

// Pull request states.
const (
	bbStateOpen       = "OPEN"
	bbStateMerged     = "MERGED"
	bbStateDeclined   = "DECLINED"
	bbStateSuperseded = "SUPERSEDED"
)

// Participant states.
const (
	bbParticipantApproved         = "approved"
	bbParticipantChangesRequested = "changes_requested"
)

// Diffstat statuses. Anything else counts as modified.
const (
	bbDiffAdded   = "added"
	bbDiffRemoved = "removed"
	bbDiffRenamed = "renamed"
)

// Source tree entry types.
const (
	bbEntryFile      = "commit_file"
	bbEntryDirectory = "commit_directory"
	bbEntryLink      = "commit_link"
)

// Merge request and task values.
const (
	bbTypePullRequest  = "pullrequest"
	bbTypeError        = "error"
	bbMergeTaskSuccess = "SUCCESS"
)

// Review endpoints: POST sets the review, DELETE takes it back.
const (
	bbReviewApprove        = "approve"
	bbReviewRequestChanges = "request-changes"
)

// Sort orders; a leading "-" is descending.
const (
	bbSortCreatedAsc     = "created_on"
	bbSortUpdatedDesc    = "-updated_on"
	bbSortTargetDateDesc = "-target.date"
)

// bbFormatMeta asks /src for an entry's metadata instead of its bytes.
const bbFormatMeta = "meta"

// jsonNull is a JSON null kept in a json.RawMessage.
const jsonNull = "null"

// OAuth callback. The consumer's callback URL must be http://localhost:8766/callback.
const (
	oauthCallbackPort = 8766
	oauthCallbackPath = "/callback"
)

const oauthHint = "Bitbucket sign-in needs " + configuration.EnvBitbucketOAuthClientID + " and " + configuration.EnvBitbucketOAuthClientSecret
