package model

import "time"

type Ticket struct {
	ID                 string    `json:"id"`
	CustomerName       string    `json:"customer_name"`
	Email              string    `json:"email"`
	Subject            string    `json:"subject"`
	Description        string    `json:"description"`
	Category           string    `json:"category"`
	Priority           string    `json:"priority"`
	Status             string    `json:"status"`
	AssignedTeam       string    `json:"assigned_team"`
	AutomationComplete bool      `json:"automation_complete"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type CreateTicket struct {
	CustomerName string `json:"customer_name"`
	Email        string `json:"email"`
	Subject      string `json:"subject"`
	Description  string `json:"description"`
}
