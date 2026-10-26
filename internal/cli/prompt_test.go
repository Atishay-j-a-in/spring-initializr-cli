package cli

import (
	"bytes"
	"strings"
	"testing"
)

func searchItems() []SearchItem {
	return []SearchItem{
		{Display: "Web / Spring Web (web)", Description: "Build web apps with MVC.", Search: "web / spring web (web) build web apps with mvc."},
		{Display: "Web / Spring WebFlux (webflux)", Description: "Reactive web support.", Search: "web / spring webflux (webflux) reactive web support."},
		{Display: "SQL / Spring Data JPA (data-jpa)", Description: "JPA persistence.", Search: "sql / spring data jpa (data-jpa) jpa persistence."},
	}
}

func TestSearchAdd(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("reactive\nweb\n1\n\n")
	indexes, err := NewPrompter(input, &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 2 || indexes[0] != 1 || indexes[1] != 0 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
}

func TestSearchAddAllMatches(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("spring\na\n\n")
	indexes, err := NewPrompter(input, &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 3 || indexes[0] != 0 || indexes[1] != 1 || indexes[2] != 2 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
}

func TestSearchAddNoMatches(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("zzz\n\n")
	indexes, err := NewPrompter(input, &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 0 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
	if !strings.Contains(out.String(), `No dependencies matched "zzz"`) {
		t.Fatalf("expected no-match warning, got %q", out.String())
	}
}

func TestSearchAddInvalidNumber(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("web\n9\n2\n\n")
	indexes, err := NewPrompter(input, &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 1 || indexes[0] != 1 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
	if !strings.Contains(out.String(), "enter unique numbers") {
		t.Fatalf("expected number validation error, got %q", out.String())
	}
}

func TestSearchAddDuplicate(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("reactive\nwebflux\n1\n\n")
	indexes, err := NewPrompter(input, &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 1 || indexes[0] != 1 {
		t.Fatalf("unexpected indexes: %v, output:\n%s", indexes, out.String())
	}
	if !strings.Contains(out.String(), "is already selected") {
		t.Fatalf("expected duplicate notice, got %q", out.String())
	}
}

func TestSearchAddEmpty(t *testing.T) {
	var out bytes.Buffer
	indexes, err := NewPrompter(strings.NewReader("\n"), &out, Theme{}).SearchAdd(searchItems())
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 0 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
}

func TestSearchAddNoItems(t *testing.T) {
	var out bytes.Buffer
	indexes, err := NewPrompter(strings.NewReader(""), &out, Theme{}).SearchAdd(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 0 {
		t.Fatalf("unexpected indexes: %v", indexes)
	}
}

func TestSearchAddCancellation(t *testing.T) {
	_, err := NewPrompter(strings.NewReader("q\n"), &bytes.Buffer{}, Theme{}).SearchAdd(searchItems())
	if err != ErrCanceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
