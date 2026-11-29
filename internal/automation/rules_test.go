package automation

import "testing"

func TestClassifyRoutesAndPrioritizesTickets(t *testing.T) {
	tests := []struct {
		name, subject, description, category, priority, team string
	}{
		{"urgent billing", "Refund is urgent", "", "billing", "urgent", "billing-support"},
		{"technical issue", "Login error", "", "technical", "normal", "technical-support"},
		{"account", "Profile update", "", "account", "normal", "account-support"},
		{"default", "Question", "Need some information", "general", "normal", "general-support"},
		{
			"server connection failure",
			"Urgent: server connection failure",
			"Cannot connect to the company server",
			"technical",
			"urgent",
			"technical-support",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Classify(tt.subject, tt.description)
			if got.Category != tt.category || got.Priority != tt.priority || got.Team != tt.team {
				t.Fatalf("Classify() = %+v, want category=%q priority=%q team=%q", got, tt.category, tt.priority, tt.team)
			}
		})
	}
}
