package main

import (
	"os"

	"github.com/rmc8/gomp-t3/internal/launcher"
)

func main() {
	os.Exit(launcher.Run(os.Args[1:]))
}
