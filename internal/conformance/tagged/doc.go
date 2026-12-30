// Package tagged is a fixture that runs only with build tags. Its test
// checks that Conform's second run is built with the tags of the first: the
// model is read from the files those tags select, and the code that runs
// must be the same files.
package tagged
