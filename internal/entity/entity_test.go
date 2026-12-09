package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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
		{name: "too many parts", in: "a/b/c", wantErr: true},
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
