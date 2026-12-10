package sbis

import "testing"

func TestCounterpartyApproval(t *testing.T) {
	for _, tc := range []struct {
		direction, name, code string
		want                  bool
	}{
		{"Исходящий", "Уведомление о приеме", "7", true},
		{"Исходящий", "Утверждение", "7", true},
		{"Входящий", "Утверждение", "7", false},
		{"Исходящий", "Отправка", "4", false},
		{"Исходящий", "Извещение о получении", "7", false},
		{"Исходящий", "Утверждение", "10", false},
	} {
		e := event{Name: tc.name}
		e.State.Code = tc.code
		if got := eventSignedByCounterparty(document{Direction: tc.direction}, e); got != tc.want {
			t.Errorf("%s / %s / %s: got %t, want %t", tc.direction, tc.name, tc.code, got, tc.want)
		}
	}
}
