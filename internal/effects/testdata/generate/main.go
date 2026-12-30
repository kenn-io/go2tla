// Command gen calls every function of package lib and reports what each did to
// what it was given, one JSON object a line.
package main

import "example.com/gen/lib"

func main() { lib.Report() }
