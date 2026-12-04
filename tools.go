//go:build tools

// Package main pins the generator and its transitive dependencies so
// `go mod tidy` keeps the modules needed by `go generate`.
package main

import _ "github.com/metruzanca/gothic/cmd/gothic"
