package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWikiGlobal_Check(t *testing.T) {
	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(caFile, []byte("pem"), 0o600))
	t.Run("an https URL is accepted", func(t *testing.T) {
		require.NoError(t, (&WikiGlobal{URL: "https://wiki.example.com"}).Check(dir))
	})
	t.Run("http to a loopback host is accepted", func(t *testing.T) {
		require.NoError(t, (&WikiGlobal{URL: "http://127.0.0.1:8890"}).Check(dir))
	})
	t.Run("plain http to a remote host is invalid", func(t *testing.T) {
		err := (&WikiGlobal{URL: "http://wiki.example.com"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "wiki.global.url")
	})
	t.Run("a URL without a host is invalid", func(t *testing.T) {
		err := (&WikiGlobal{URL: "https:///path"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("a timeout under one second is invalid", func(t *testing.T) {
		err := (&WikiGlobal{URL: "https://wiki.example.com", Timeout: "500ms"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "wiki.global.timeout")
	})
	t.Run("a timeout over two minutes is invalid", func(t *testing.T) {
		err := (&WikiGlobal{URL: "https://wiki.example.com", Timeout: "3m"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
	})
	t.Run("a certificate without its key is invalid", func(t *testing.T) {
		err := (&WikiGlobal{URL: "https://wiki.example.com", CertFile: "client.pem"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "key_file")
	})
	t.Run("a CA file that does not exist is invalid, naming the key", func(t *testing.T) {
		err := (&WikiGlobal{URL: "https://wiki.example.com", CAFile: "missing.pem"}).Check(dir)
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "wiki.global.ca_file")
	})
	t.Run("a CA file that exists is accepted, relative to the config dir", func(t *testing.T) {
		require.NoError(t, (&WikiGlobal{URL: "https://wiki.example.com", CAFile: "ca.pem"}).Check(dir))
	})
	t.Run("a table without a URL checks nothing", func(t *testing.T) {
		require.NoError(t, (&WikiGlobal{Timeout: "bogus"}).Check(dir))
	})
}

func TestWikiGlobal_RequestTimeout(t *testing.T) {
	t.Run("defaults to 15 seconds when unset", func(t *testing.T) {
		assert.Equal(t, 15*time.Second, (&WikiGlobal{}).RequestTimeout())
	})
	t.Run("reads the timeout", func(t *testing.T) {
		assert.Equal(t, 30*time.Second, (&WikiGlobal{Timeout: "30s"}).RequestTimeout())
	})
	t.Run("falls back to the default when unreadable", func(t *testing.T) {
		assert.Equal(t, 15*time.Second, (&WikiGlobal{Timeout: "soon"}).RequestTimeout())
	})
}

func TestWikiGlobal_CacheOn(t *testing.T) {
	t.Run("the cache is on by default", func(t *testing.T) {
		assert.True(t, (&WikiGlobal{}).CacheOn())
	})
	t.Run("cache = false turns it off", func(t *testing.T) {
		off := false
		assert.False(t, (&WikiGlobal{Cache: &off}).CacheOn())
	})
}

func TestWikiGlobal_Path(t *testing.T) {
	g := &WikiGlobal{}
	t.Run("a relative file is under the config dir", func(t *testing.T) {
		assert.Equal(t, filepath.Join("/cfg", "ca.pem"), g.Path("/cfg", "ca.pem"))
	})
	t.Run("an absolute file is kept", func(t *testing.T) {
		assert.Equal(t, "/etc/ca.pem", g.Path("/cfg", "/etc/ca.pem"))
	})
}
