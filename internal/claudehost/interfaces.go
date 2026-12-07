package claudehost

import "io/fs"

// fileReader reads a token file. osFiles is the real one.
//
//go:generate go tool moq -out moq_test.go . fileReader
type fileReader interface {
	Stat(path string) (fs.FileInfo, error)
	ReadFile(path string) ([]byte, error)
}
