package main

import (
	_ "embed"
	mygoui "github.com/egoist/mygo/ui"
	"kaliumdrive/client"
	"kaliumdrive/client/ui"
)

//go:embed LICENSE
var license string

func main() { client.Run(license, mygoui.View(ui.Root)) }
