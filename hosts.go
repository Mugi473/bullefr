package main

import "strings"

var testAPI string // jamais renseigné dans la version Windows

func apiBase(p, key string) string {
	if testAPI != "" {
		return testAPI
	}
	switch p {
	case "openai":
		return "https://api.openai.com"
	case "gemini":
		return "https://generativelanguage.googleapis.com"
	case "deepl":
		if strings.HasSuffix(key, ":fx") {
			return "https://api-free.deepl.com"
		}
		return "https://api.deepl.com"
	}
	return "https://api.anthropic.com"
}
