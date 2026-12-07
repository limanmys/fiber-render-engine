package helpers

import "strings"

// Contains checks if string contains needle
func Contains(items []string, str string) bool {
	for _, item := range items {
		if item == str {
			return true
		}
	}

	return false
}

// ContainsFold checks if items contains str, ignoring case
func ContainsFold(items []string, str string) bool {
	for _, item := range items {
		if strings.EqualFold(item, str) {
			return true
		}
	}

	return false
}
