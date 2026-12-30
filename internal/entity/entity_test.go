package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolveRepoRef(t *testing.T) {
	const ado = "organization/project/repo"
	tests := []struct {
		name         string
		in           string
		defaultOwner string
		format       string
		want         RepoRef
		wantErr      bool
	}{
		{name: "full", in: "acme/web/api", format: ado, want: RepoRef{Owner: "acme/web", Name: "api"}},
		{name: "project/repo takes the default organization", in: "web/api", defaultOwner: "acme", format: ado, want: RepoRef{Owner: "acme/web", Name: "api"}},
		{name: "project/repo with a default project keeps its own project", in: "ops/infra", defaultOwner: "acme/web", format: ado, want: RepoRef{Owner: "acme/ops", Name: "infra"}},
		{name: "repo takes organization and project", in: "api", defaultOwner: "acme/web", format: ado, want: RepoRef{Owner: "acme/web", Name: "api"}},
		{name: "repo with only a default organization", in: "api", defaultOwner: "acme", format: ado, wantErr: true},
		{name: "project/repo without a default", in: "web/api", format: ado, wantErr: true},
		{name: "too many parts", in: "a/b/c/d", format: ado, wantErr: true},
		{name: "bitbucket full", in: "acme/api", format: "workspace/repo", want: RepoRef{Owner: "acme", Name: "api"}},
		{name: "bitbucket rejects three parts", in: "a/b/c", format: "workspace/repo", wantErr: true},
		{name: "no format parses as before", in: "a/b/c", want: RepoRef{Owner: "a/b", Name: "c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveRepoRef(tt.in, tt.defaultOwner, tt.format)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseRepoRef(t *testing.T) {
	tests := []struct {
		name         string
		in           string
		defaultOwner string
		want         RepoRef
		wantErr      bool
	}{
		{name: "full", in: "acme/api", want: RepoRef{Owner: "acme", Name: "api"}},
		{name: "trims slashes and spaces", in: " /acme/api/ ", want: RepoRef{Owner: "acme", Name: "api"}},
		{name: "default owner", in: "api", defaultOwner: "acme", want: RepoRef{Owner: "acme", Name: "api"}},
		{name: "no default owner", in: "api", wantErr: true},
		{name: "empty", in: "", wantErr: true},
		{name: "nested owner", in: "org/project/repo", want: RepoRef{Owner: "org/project", Name: "repo"}},
		{name: "name with spaces", in: "org/Fleet Ops/Fleet Ops", want: RepoRef{Owner: "org/Fleet Ops", Name: "Fleet Ops"}},
		{name: "empty owner segment", in: "org//repo", wantErr: true},
		{name: "empty owner", in: "/b", defaultOwner: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseRepoRef(tt.in, tt.defaultOwner)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
