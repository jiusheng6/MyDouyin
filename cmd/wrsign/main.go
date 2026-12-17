package main

import (
	"fmt"
	"os"

	"douyin/internal/weread"
)

func main() {
	fmt.Println(weread.GenSignature(os.Args[1:]))
}
