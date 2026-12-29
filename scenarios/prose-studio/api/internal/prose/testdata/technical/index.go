package main

import (
	"fmt"
	"unicode/utf16"
)

func main() {
	text := "A🙂B"
	prefix := "A🙂"
	fmt.Println(len(text), len(prefix), len([]rune(prefix)), len(utf16.Encode([]rune(prefix))))
}
