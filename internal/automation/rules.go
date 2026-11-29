package automation

import "strings"

type Classification struct {
	Category string
	Priority string
	Team     string
}

func Classify(subject, description string) Classification {
	text := strings.ToLower(subject + " " + description)

	result := Classification{
		Category: "general",
		Priority: "normal",
		Team:     "general-support",
	}

	switch {
	case containsAny(text,
		"invoice", "payment", "refund", "billing",
		"оплат", "счет", "счёт", "возврат",
	):
		result.Category, result.Team = "billing", "billing-support"

	case containsAny(text,
		"password", "login", "error", "bug", "crash", "technical",
		"server", "connection", "connect", "network",
		"database", "timeout", "failure", "failed", "unavailable",
		"вход", "ошиб", "сбой", "парол", "сервер",
		"соедин", "сеть",
	):
		result.Category, result.Team = "technical", "technical-support"

	case containsAny(text,
		"account", "profile", "аккаунт", "профил",
	):
		result.Category, result.Team = "account", "account-support"
	}

	switch {
	case containsAny(text,
		"critical", "urgent", "outage",
		"не работает", "критич", "срочно",
	):
		result.Priority = "urgent"

	case containsAny(text,
		"asap", "important", "blocked",
		"важно", "заблок",
	):
		result.Priority = "high"
	}

	return result
}

func containsAny(text string, keywords ...string) bool {
	for _, keyword := range keywords {
		if strings.Contains(text, keyword) {
			return true
		}
	}

	return false
}
