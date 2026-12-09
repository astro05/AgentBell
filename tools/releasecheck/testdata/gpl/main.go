// SPDX-License-Identifier: MIT

// Command fixture is a program that depends on a GPL-licensed module, for the test that a release
// with one fails its licence check (SPEC-Distribution-001 AC-03).
package main

import "example.com/gpl"

func main() { gpl.Hello() }
