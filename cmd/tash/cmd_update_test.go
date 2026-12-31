package main

import "testing"

func TestCmdUpdateValidatesArgumentsBeforeNetwork(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"unexpected positional", []string{"extra"}, 2},
		{"version and ref conflict", []string{"--version", "1.2.2", "--ref", "main"}, 2},
		{"invalid version/ref", []string{"--version", "../bad ref"}, 1},
		{"invalid explicit ref", []string{"--ref", "a..b"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cmdUpdate(tc.args); got != tc.want {
				t.Fatalf("cmdUpdate(%v) = %d, want %d", tc.args, got, tc.want)
			}
		})
	}
}
