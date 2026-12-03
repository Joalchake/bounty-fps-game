//go:build !js

package main

import "embed"

//go:embed web
var content embed.FS
