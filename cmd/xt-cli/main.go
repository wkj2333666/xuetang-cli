package main

import (
	"context"
	"os"

	"github.com/wkj2333666/xuetang-cli/internal/cli"
)

func main() {
	os.Exit(cli.Execute(context.Background()))
}
