// Command mahsang is the MahsaNG desktop GUI (Windows/Linux), built on Fyne.
package main

import (
	"os"

	"mahsang/internal/fulltunnel"
	"mahsang/internal/logx"
	"mahsang/internal/ui"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == fulltunnel.Arg {
		os.Exit(fulltunnel.Helper(os.Args[2:]))
	}
	logx.Setup()
	ui.New().Run()
}
