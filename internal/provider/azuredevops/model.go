package azuredevops

import (
	"encoding/json"
	"strings"
	"time"
)

// adoTime parses Azure DevOps dates. Some fields come without a zone or as
// "0001-01-01T00:00:00" for "never", which time.Time's own parser rejects.
type adoTime struct{ time.Time }

func (t *adoTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" || strings.HasPrefix(s, "0001-01-01") {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if v, err := time.Parse(layout, s); err == nil {
			t.Time = v.UTC()
			return nil
		}
	}
	return nil
}

type adoList[T any] struct {
	Count int `json:"count"`
	Value []T `json:"value"`
}

type adoIdentity struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	UniqueName  string `json:"uniqueName"`
}

type adoProject struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Visibility     string  `json:"visibility"`
	LastUpdateTime adoTime `json:"lastUpdateTime"`
}

type adoRepo struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	DefaultBranch string     `json:"defaultBranch"`
	WebURL        string     `json:"webUrl"`
	IsDisabled    bool       `json:"isDisabled"`
	Project       adoProject `json:"project"`
}

type adoRef struct {
	Name     string `json:"name"`
	ObjectID string `json:"objectId"`
}

type adoRefUpdate struct {
	Name        string `json:"name"`
	OldObjectID string `json:"oldObjectId"`
	NewObjectID string `json:"newObjectId"`
}

type adoRefUpdateResult struct {
	Name          string `json:"name"`
	NewObjectID   string `json:"newObjectId"`
	Success       bool   `json:"success"`
	UpdateStatus  string `json:"updateStatus"`
	CustomMessage string `json:"customMessage"`
}

type adoGitUser struct {
	Name  string  `json:"name"`
	Email string  `json:"email"`
	Date  adoTime `json:"date"`
}

type adoCommit struct {
	CommitID  string     `json:"commitId"`
	Author    adoGitUser `json:"author"`
	Committer adoGitUser `json:"committer"`
	Comment   string     `json:"comment"`
	Parents   []string   `json:"parents"`
	RemoteURL string     `json:"remoteUrl"`
}

type adoCommitRef struct {
	CommitID string `json:"commitId"`
}

type adoReviewer struct {
	adoIdentity
	Vote int `json:"vote"`
}

type adoCompletion struct {
	DeleteSourceBranch bool   `json:"deleteSourceBranch"`
	MergeStrategy      string `json:"mergeStrategy,omitempty"`
	MergeCommitMessage string `json:"mergeCommitMessage,omitempty"`
}

type adoPR struct {
	PullRequestID         int            `json:"pullRequestId"`
	Status                string         `json:"status"`
	Title                 string         `json:"title"`
	Description           string         `json:"description"`
	IsDraft               bool           `json:"isDraft"`
	CreatedBy             adoIdentity    `json:"createdBy"`
	CreationDate          adoTime        `json:"creationDate"`
	ClosedDate            adoTime        `json:"closedDate"`
	SourceRefName         string         `json:"sourceRefName"`
	TargetRefName         string         `json:"targetRefName"`
	MergeStatus           string         `json:"mergeStatus"`
	MergeFailureMessage   string         `json:"mergeFailureMessage"`
	LastMergeSourceCommit *adoCommitRef  `json:"lastMergeSourceCommit"`
	LastMergeTargetCommit *adoCommitRef  `json:"lastMergeTargetCommit"`
	LastMergeCommit       *adoCommitRef  `json:"lastMergeCommit"`
	Reviewers             []adoReviewer  `json:"reviewers"`
	CompletionOptions     *adoCompletion `json:"completionOptions"`
}

type adoComment struct {
	ID              int         `json:"id"`
	ParentCommentID int         `json:"parentCommentId"`
	Author          adoIdentity `json:"author"`
	Content         string      `json:"content"`
	PublishedDate   adoTime     `json:"publishedDate"`
	LastUpdatedDate adoTime     `json:"lastUpdatedDate"`
	CommentType     string      `json:"commentType"`
	IsDeleted       bool        `json:"isDeleted"`
}

type adoPosition struct {
	Line   int `json:"line"`
	Offset int `json:"offset"`
}

type adoThreadContext struct {
	FilePath       string       `json:"filePath"`
	LeftFileStart  *adoPosition `json:"leftFileStart,omitempty"`
	LeftFileEnd    *adoPosition `json:"leftFileEnd,omitempty"`
	RightFileStart *adoPosition `json:"rightFileStart,omitempty"`
	RightFileEnd   *adoPosition `json:"rightFileEnd,omitempty"`
}

// adoProperty is one entry of a thread's property bag; $value is a string or a number.
type adoProperty struct {
	Value json.RawMessage `json:"$value"`
}

func (p adoProperty) String() string {
	var s string
	if json.Unmarshal(p.Value, &s) == nil {
		return s
	}
	return string(p.Value)
}

type adoThread struct {
	ID            int                    `json:"id"`
	PublishedDate adoTime                `json:"publishedDate"`
	Comments      []adoComment           `json:"comments"`
	Status        string                 `json:"status"`
	ThreadContext *adoThreadContext      `json:"threadContext"`
	Properties    map[string]adoProperty `json:"properties"`
	IsDeleted     bool                   `json:"isDeleted"`
}

type adoItem struct {
	ObjectID         string `json:"objectId"`
	OriginalObjectID string `json:"originalObjectId"`
	GitObjectType    string `json:"gitObjectType"`
	CommitID         string `json:"commitId"`
	Path             string `json:"path"`
	IsFolder         bool   `json:"isFolder"`
}

type adoChange struct {
	Item             adoItem `json:"item"`
	ChangeType       string  `json:"changeType"`
	SourceServerItem string  `json:"sourceServerItem"`
	OriginalPath     string  `json:"originalPath"`
}

type adoCommitDiffs struct {
	Changes            []adoChange `json:"changes"`
	AllChangesIncluded bool        `json:"allChangesIncluded"`
	CommonCommit       string      `json:"commonCommit"`
	AheadCount         int         `json:"aheadCount"`
}

type adoSearchResults struct {
	Count    int            `json:"count"`
	Results  []adoSearchHit `json:"results"`
	InfoCode int            `json:"infoCode"`
}

type adoSearchHit struct {
	Path    string `json:"path"`
	Project struct {
		Name string `json:"name"`
	} `json:"project"`
	Repository struct {
		Name string `json:"name"`
	} `json:"repository"`
	Matches map[string][]struct {
		CharOffset int `json:"charOffset"`
		Length     int `json:"length"`
	} `json:"matches"`
}

type adoConnection struct {
	AuthenticatedUser struct {
		ID string `json:"id"`
	} `json:"authenticatedUser"`
}

type adoPush struct {
	Commits []adoCommitRef `json:"commits"`
}
