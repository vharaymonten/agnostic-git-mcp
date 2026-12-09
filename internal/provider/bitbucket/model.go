package bitbucket

import (
	"encoding/json"
	"time"
)

// Bitbucket JSON shapes. Only fields we map are declared.

type bbPage[T any] struct {
	Values []T    `json:"values"`
	Next   string `json:"next"`
	Size   *int   `json:"size"`
}

type bbLink struct {
	Href string `json:"href"`
}

type bbLinks struct {
	HTML bbLink `json:"html"`
	Self bbLink `json:"self"`
}

type bbAccount struct {
	UUID        string `json:"uuid"`
	AccountID   string `json:"account_id"`
	Nickname    string `json:"nickname"`
	DisplayName string `json:"display_name"`
}

type bbNamed struct {
	Name string `json:"name"`
}

type bbHash struct {
	Hash string `json:"hash"`
}

type bbFullName struct {
	FullName string `json:"full_name"`
}

type bbRepo struct {
	FullName    string    `json:"full_name"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	IsPrivate   bool      `json:"is_private"`
	Language    string    `json:"language"`
	UpdatedOn   time.Time `json:"updated_on"`
	MainBranch  *bbNamed  `json:"mainbranch"`
	Links       bbLinks   `json:"links"`
}

type bbSide struct {
	Branch     bbNamed     `json:"branch"`
	Commit     *bbHash     `json:"commit"`
	Repository *bbFullName `json:"repository"`
}

type bbParticipant struct {
	User     bbAccount `json:"user"`
	Role     string    `json:"role"`
	Approved bool      `json:"approved"`
	State    *string   `json:"state"`
}

type bbPR struct {
	ID                int             `json:"id"`
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	State             string          `json:"state"`
	Draft             bool            `json:"draft"`
	Author            bbAccount       `json:"author"`
	Source            bbSide          `json:"source"`
	Destination       bbSide          `json:"destination"`
	Reviewers         []bbAccount     `json:"reviewers"`
	Participants      []bbParticipant `json:"participants"`
	CloseSourceBranch bool            `json:"close_source_branch"`
	MergeCommit       *bbHash         `json:"merge_commit"`
	CommentCount      int             `json:"comment_count"`
	TaskCount         int             `json:"task_count"`
	Links             bbLinks         `json:"links"`
	CreatedOn         time.Time       `json:"created_on"`
	UpdatedOn         time.Time       `json:"updated_on"`
}

type bbInline struct {
	Path string `json:"path"`
	From *int   `json:"from,omitempty"`
	To   *int   `json:"to,omitempty"`
}

type bbContent struct {
	Raw string `json:"raw"`
}

type bbComment struct {
	ID         int               `json:"id"`
	Content    bbContent         `json:"content"`
	User       bbAccount         `json:"user"`
	Inline     *bbInline         `json:"inline"`
	Parent     *struct{ ID int } `json:"parent"`
	Deleted    bool              `json:"deleted"`
	Resolution json.RawMessage   `json:"resolution"`
	Links      bbLinks           `json:"links"`
	CreatedOn  time.Time         `json:"created_on"`
	UpdatedOn  time.Time         `json:"updated_on"`
}

type bbCommit struct {
	Hash    string `json:"hash"`
	Message string `json:"message"`
	Author  struct {
		Raw  string     `json:"raw"`
		User *bbAccount `json:"user"`
	} `json:"author"`
	Date    time.Time `json:"date"`
	Parents []bbHash  `json:"parents"`
	Links   bbLinks   `json:"links"`
}

type bbBranch struct {
	Name   string   `json:"name"`
	Target bbCommit `json:"target"`
	Links  bbLinks  `json:"links"`
}

type bbDiffStat struct {
	Status       string     `json:"status"`
	LinesAdded   int        `json:"lines_added"`
	LinesRemoved int        `json:"lines_removed"`
	Old          *bbPathRef `json:"old"`
	New          *bbPathRef `json:"new"`
}

type bbPathRef struct {
	Path string `json:"path"`
}

type bbTreeEntry struct {
	Type   string    `json:"type"`
	Path   string    `json:"path"`
	Size   int64     `json:"size"`
	Commit *bbCommit `json:"commit"`
}

type bbSearchHit struct {
	ContentMatchCount int `json:"content_match_count"`
	ContentMatches    []struct {
		Lines []struct {
			Line     int `json:"line"`
			Segments []struct {
				Text string `json:"text"`
			} `json:"segments"`
		} `json:"lines"`
	} `json:"content_matches"`
	File struct {
		Path   string  `json:"path"`
		Links  bbLinks `json:"links"`
		Commit *struct {
			Repository *bbFullName `json:"repository"`
		} `json:"commit"`
	} `json:"file"`
}

type bbActivity struct {
	Update *struct {
		State  string    `json:"state"`
		Title  string    `json:"title"`
		Date   time.Time `json:"date"`
		Author bbAccount `json:"author"`
	} `json:"update"`
	Approval *struct {
		Date time.Time `json:"date"`
		User bbAccount `json:"user"`
	} `json:"approval"`
	ChangesRequested *struct {
		Date time.Time `json:"date"`
		User bbAccount `json:"user"`
	} `json:"changes_requested"`
	Comment *bbComment `json:"comment"`
}

type bbMergeTask struct {
	TaskStatus  string          `json:"task_status"`
	MergeResult json.RawMessage `json:"merge_result"`
}
