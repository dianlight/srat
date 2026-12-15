package filesystem

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsInvalidFilesystemSuperblockError(t *testing.T) {
	testCases := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
		{
			name: "tune2fs invalid superblock",
			err:  errors.New(`tune2fs failed with exit code 1: Couldn't find valid filesystem superblock`),
			want: true,
		},
		{
			name: "tune2fs bad magic number",
			err:  errors.New("tune2fs: Bad magic number in super-block while trying to open /dev/sdb1"),
			want: true,
		},
		{
			name: "case insensitive match",
			err:  errors.New("TUNE2FS: COULD NOT FIND VALID FILESYSTEM SUPERBLOCK"),
			want: true,
		},
		{
			name: "alternative superblock wording",
			err:  errors.New("tune2fs: Can't find a valid filesystem superblock"),
			want: true,
		},
		{
			name: "bad magic number without hyphen",
			err:  errors.New("tune2fs: Bad magic number in superblock"),
			want: true,
		},
		{
			name: "missing helper is not an invalid superblock",
			err:  errors.New(`exec: "tune2fs": executable file not found in $PATH`),
			want: false,
		},
		{
			name: "device access failure is not an invalid superblock",
			err:  errors.New("permission denied"),
			want: false,
		},
		{
			name: "unexpected tune2fs failure is not an invalid superblock",
			err:  errors.New("tune2fs failed with exit code 2: unexpected failure"),
			want: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsInvalidFilesystemSuperblockError(tc.err))
		})
	}
}
