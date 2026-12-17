package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// PATCH-семантика критична для админки: absent ≠ null ≠ значение.
func TestPatchUserInputMarshal(t *testing.T) {
	in := PatchUserInput{
		Name:       SomeStr("Иван"),
		Email:      NullStr(),
		NotifyHour: NullInt(),
		WebhookURL: SomeStr("https://example.com/hook"),
		Latitude:   SomeFloat(55.75),
		Longitude:  NullFloat(),
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Заданные поля присутствуют (null — явный JSON null).
	for _, k := range []string{"name", "email", "notify_hour", "webhook_url", "latitude", "longitude"} {
		if _, ok := m[k]; !ok {
			t.Errorf("field %q missing in %s", k, b)
		}
	}
	if string(m["email"]) != "null" {
		t.Errorf("email = %s, want null", m["email"])
	}
	if string(m["notify_hour"]) != "null" {
		t.Errorf("notify_hour = %s, want null", m["notify_hour"])
	}
	if string(m["name"]) != `"Иван"` {
		t.Errorf("name = %s", m["name"])
	}
	// Незаданные поля отсутствуют вовсе.
	for _, k := range []string{"locale", "birth_date"} {
		if _, ok := m[k]; ok {
			t.Errorf("unset field %q must be omitted, got %s", k, m[k])
		}
	}

	// Пустой ввод — пустой объект (ничего не менять).
	empty, err := json.Marshal(PatchUserInput{})
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	if strings.TrimSpace(string(empty)) != "{}" {
		t.Errorf("empty patch = %s, want {}", empty)
	}
}

func TestCodeOfIsCode(t *testing.T) {
	err := &testErr{"email_taken: email уже зарегистрирован"}
	if got := CodeOf(err); got != "email_taken" {
		t.Errorf("CodeOf = %q", got)
	}
	if !IsCode(err, "email_taken") || IsCode(err, "user_not_found") {
		t.Errorf("IsCode mismatch")
	}
	if CodeOf(nil) != "" || IsCode(nil, "") {
		t.Errorf("nil error must have empty code")
	}
	if CodeOf(&testErr{"backend: HTTP 502"}) != "backend" {
		t.Errorf("fallback code = %q", CodeOf(&testErr{"backend: HTTP 502"}))
	}
}

type testErr struct{ s string }

func (e *testErr) Error() string { return e.s }
