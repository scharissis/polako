package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
)

// answers reads what the operator types at a question, for every verb that
// asks one. One per command: a second bufio.Scanner over the same stdin would
// silently drop whatever the first had already read ahead.
type answers struct {
	scan  *bufio.Scanner
	out   io.Writer
	ended bool
}

func newAnswers(in io.Reader, out io.Writer) *answers {
	return &answers{scan: bufio.NewScanner(in), out: out}
}

// ask prints question and reads one line. ok is false when there is no
// answer: stdin ended (Ctrl+D), or ctx was cancelled (Ctrl+C), which a caller
// tells apart by ctx.Err(). Once ctx is cancelled it neither prints nor reads.
//
// A blocked read can't be cancelled, so it runs on its own goroutine, and
// Ctrl+C leaves it behind for the process's exit to end. It reads only when
// asked, never ahead: ssh may prompt on the same terminal between questions,
// and a waiting read would eat what's typed there.
func (a *answers) ask(ctx context.Context, question string) (answer string, ok bool) {
	if ctx.Err() != nil {
		return "", false
	}
	fmt.Fprint(a.out, question)
	if a.ended {
		return "", false
	}
	read := make(chan bool, 1)
	go func() { read <- a.scan.Scan() }()
	select {
	case ok = <-read:
		if !ok {
			// Windows ends a console read at Ctrl+C, and a closing terminal
			// ends it anywhere, either one just before the handler cancels ctx.
			a.ended = true
			sleep(ctx, signalGrace)
		}
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		// Off the question's line, for the "interrupted" line endReport prints.
		fmt.Fprintln(a.out)
		return "", false
	}
	if !ok {
		return "", false
	}
	return a.scan.Text(), true
}
