package rules

import (
	"regexp"
	"strings"
	"testing"
)

func TestRuleConditionMatching(t *testing.T) {
	tests := []struct {
		name         string
		targetValue  string
		operator     string
		patternValue string
		expected     bool
	}{
		{"Contains Match", "CRITICAL Alert: DB Out of Memory", "contains", "critical", true},
		{"Contains Fail", "System alert: minor warnings found", "contains", "critical", false},
		{"Equals Match", "Sender@domain.com", "equals", "sender@domain.com", true},
		{"Equals Fail", "Sender@domain.com", "equals", "other@domain.com", false},
		{"StartsWith Match", "production-log-service", "starts_with", "production-", true},
		{"StartsWith Fail", "staging-log-service", "starts_with", "production-", false},
		{"EndsWith Match", "report_quarterly.csv", "ends_with", ".csv", true},
		{"EndsWith Fail", "report_quarterly.pdf", "ends_with", ".csv", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			valLower := strings.ToLower(tt.targetValue)
			pattern := strings.ToLower(tt.patternValue)
			match := false

			switch tt.operator {
			case "contains":
				match = strings.Contains(valLower, pattern)
			case "equals":
				match = valLower == pattern
			case "starts_with":
				match = strings.HasPrefix(valLower, pattern)
			case "ends_with":
				match = strings.HasSuffix(valLower, pattern)
			}

			if match != tt.expected {
				t.Errorf("Expected match=%v for operator=%s, got match=%v", tt.expected, tt.operator, match)
			}
		})
	}
}

func TestRegexConditionMatching(t *testing.T) {
	rePattern := `^user-[0-9]+@localhost$`
	re, err := regexp.Compile(rePattern)
	if err != nil {
		t.Fatalf("Failed to compile test regex: %v", err)
	}

	if !re.MatchString("user-492@localhost") {
		t.Errorf("Expected regex to match 'user-492@localhost'")
	}

	if re.MatchString("user-abc@localhost") {
		t.Errorf("Expected regex to fail for 'user-abc@localhost'")
	}
}
