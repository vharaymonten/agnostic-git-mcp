package azuredevops

import (
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

// repoFormat names the parts of a full repository name.
const repoFormat = "organization/project/repo"

// API versions. connectionData exists only as a preview.
const (
	apiVersion        = "7.1"
	apiVersionPreview = apiVersion + "-preview"
)

// continuationHeader carries the next page's token on endpoints without $skip.
const continuationHeader = "X-Ms-Continuationtoken"

// errNotOrgUser is the error code for an identity that is not a user of the organization.
const errNotOrgUser = "TF400813"

// Client limits.
const (
	maxResponseBytes      = 20 << 20
	maxTokenResponseBytes = 1 << 20
	maxRedirects          = 5
	maxRetries            = 2
	maxRetryWait          = 10 * time.Second
	maxAPIMessage         = 300
	maxLoggedBody         = 500  // bytes of an error body kept for logs
	maxActivityBody       = 200  // bytes of a comment shown in the activity list
	binarySniffBytes      = 8000 // bytes checked to tell binary from text, as git does
)

// Entra ID OAuth values.
const (
	// devOpsScope is the Azure DevOps resource's well-known application id, as an OAuth scope.
	devOpsScope            = "499b84ac-1321-427f-aa17-267ca6975798/.default"
	grantClientCredentials = "client_credentials"
	// scopeOfflineAccess asks for a refresh token.
	scopeOfflineAccess  = "offline_access"
	promptSelectAccount = "select_account"
)

const oauthHint = "Azure DevOps sign-in needs " + configuration.EnvEntraTenantID + " and " + configuration.EnvEntraApplicationID

// refreshBefore renews a cached token this long before it expires, so a call never starts
// with a token that runs out while it is in flight.
const refreshBefore = 5 * time.Minute

// Git refs and hashes.
const (
	refPrefix     = "refs/"
	refHeads      = "refs/heads/"
	refTags       = "refs/tags/"
	refsHeadsOnly = "heads/" // refs filter, which leaves out the "refs/" prefix

	// zeroID is the object id that stands for "no commit" when a ref is created or deleted.
	zeroID     = "0000000000000000000000000000000000000000"
	minHashLen = 7
	maxHashLen = 40
)

// Version descriptor types.
const (
	versionBranch = "branch"
	versionTag    = "tag"
	versionCommit = "commit"
)

// Query parameter prefixes.
const (
	prefixCriteria            = "searchCriteria."
	prefixCriteriaItemVersion = "searchCriteria.itemVersion."
	prefixVersionDescriptor   = "versionDescriptor."
)

// Values of the $format parameter.
const (
	formatJSON        = "json"
	formatOctetStream = "octetstream"
)

// Values of the recursionLevel parameter.
const (
	recursionOneLevel = "OneLevel"
	recursionFull     = "Full"
)

// Git object types.
const (
	objectTree   = "tree"
	objectCommit = "commit" // a submodule
)

// Change types. The API may answer with a comma list such as "rename, edit".
const (
	changeAdd    = "add"
	changeEdit   = "edit"
	changeDelete = "delete"
	changeRename = "rename"
)

// contentRawText marks pushed file content as plain text rather than base64.
const contentRawText = "rawtext"

// Pull request statuses.
const (
	statusActive    = "active"
	statusCompleted = "completed"
	statusAbandoned = "abandoned"
	statusAll       = "all" // list filter only
)

// Pull request merge statuses that mean the merge failed.
const (
	mergeConflicts        = "conflicts"
	mergeFailure          = "failure"
	mergeRejectedByPolicy = "rejectedByPolicy"
)

// Merge strategies.
const (
	strategyNoFastForward = "noFastForward"
	strategySquash        = "squash"
	strategyRebase        = "rebase"
)

// mergeTaskID is the task id a pending merge reports. Azure DevOps completes a pull request
// in the background with no task resource, so MergeStatus polls the pull request itself.
const mergeTaskID = "completion"

// Reviewer votes. 5 (approved with suggestions) and -10 (rejected) also occur in responses.
const (
	voteApprove      = 10
	voteNone         = 0
	voteWaitOnAuthor = -5
)

// Comment thread statuses, in lowercase.
const (
	threadActive   = "active"
	threadFixed    = "fixed"
	threadWontFix  = "wontfix"
	threadClosed   = "closed"
	threadByDesign = "bydesign"
)

// Comment types: requests send the number, responses carry the name.
const (
	commentTypeText   = 1
	commentTypeSystem = "system"
)

// commentIDBase packs a thread id and a comment id into the one number the comment tools
// take: comment 3 of thread 138 is 1380003. Azure DevOps numbers comments from 1 within a
// thread, so 10,000 leaves room for any real conversation.
const commentIDBase = 10000

// propThreadType is the thread property that names a system thread's type.
const propThreadType = "CodeReviewThreadType"

// System thread types.
const (
	threadTypeStatus       = "StatusUpdate"
	threadTypeVote         = "VoteUpdate"
	threadTypeRef          = "RefUpdate"
	threadTypeReviewers    = "ReviewersUpdate"
	threadTypePolicy       = "PolicyStatusUpdate"
	threadTypeMergeAttempt = "MergeAttempt"
	threadTypeDraft        = "IsDraftUpdate"
)

// visibilityPublic is a public project's visibility.
const visibilityPublic = "public"

// Identity search values.
const (
	identityFilterGeneral  = "General"
	identityMembershipNone = "None"
)

// matchContent is the code search match group for file contents.
const matchContent = "content"

// Code search infoCode values, named after the API reference.
const (
	searchReindexing         = 1
	searchIndexingNotStarted = 2
	searchOnboarding         = 6
	searchTopTrimmed         = 8
)

// Azure DevOps reports which files changed between two commits but not the patch, so diffs
// are built here from the two blob versions of each file.
const (
	diffPageSize    = 1000
	maxDiffFiles    = 1000
	maxDiffBlob     = 1 << 20 // larger files are listed but not diffed
	blobCacheBytes  = 32 << 20
	blobConcurrency = 4
	devNull         = "/dev/null" // the missing side of an added or removed file
)
