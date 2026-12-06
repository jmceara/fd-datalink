package store

import "strings"

func stringsToLower(s string) string { return strings.ToLower(s) }
func contains(s, sub string) bool    { return strings.Contains(s, sub) }
func cmpS(a, b string) int           { return strings.Compare(a, b) }
