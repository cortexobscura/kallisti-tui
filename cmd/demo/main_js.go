package main

import (
	"syscall/js"

	"github.com/cortexobscura/kallisti-tui/internal/inbox"
)

func main() {
	demo := inbox.NewDemo()
	js.Global().Set("demoFrame", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 4 || args[1].Type() != js.TypeNumber || args[2].Type() != js.TypeNumber {
			return ""
		}
		return []any{demo.Frame(args[0].String(), args[1].Int(), args[2].Int(), args[3].String()), demo.Scene()}
	}))
	select {}
}
