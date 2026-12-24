package main

import (
	"fmt"
	"os"

	"github.com/wkj2333666/xuetang-cli/internal/version"
)

func main() {
	fmt.Fprintf(os.Stdout, "xt-cli %s\n", version.Current().Version)
}
