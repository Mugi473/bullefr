//go:build !windows && !ios && !android

package main

import "os"

// Version de test uniquement
func init()                              { testAPI = os.Getenv("BULLEFR_TEST_API") }
func protect(b []byte) ([]byte, error)   { return b, nil }
func unprotect(b []byte) ([]byte, error) { return b, nil }
func pickFolder() string                 { return os.Getenv("BULLEFR_TEST_LIB") }
func hasOllama() bool                    { return false }
func startOllama() bool                  { return false }
func openSite(string)                    {}
