package wiki

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLimits(t *testing.T) {
	cases := map[string]struct{ got, want int }{
		"MaxPageBytes":        {MaxPageBytes, 1 << 20},
		"MaxFrontMatterBytes": {MaxFrontMatterBytes, 8 << 10},
		"MaxExtraKeys":        {MaxExtraKeys, 32},
		"MaxExtraString":      {MaxExtraString, 1024},
		"MaxListItems":        {MaxListItems, 64},
		"MaxTitleRunes":       {MaxTitleRunes, 200},
		"MaxTags":             {MaxTags, 32},
		"MaxAliases":          {MaxAliases, 32},
		"MaxPathBytes":        {MaxPathBytes, 200},
		"MaxPathSegments":     {MaxPathSegments, 8},
		"MaxSegmentBytes":     {MaxSegmentBytes, 64},
		"MaxPages":            {MaxPages, 10_000},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.want, c.got)
		})
	}
}
