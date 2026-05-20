package main

import (
	"fmt"
	"os"

	"packages-collector/internal/pkgcol"
)

func main() {
	if err := pkgcol.Run(os.Args[1:], pkgcol.OSDeps{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
