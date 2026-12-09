package cli

import (
	"bytes"
	"strings"
	"testing"

	"example.com/spring-create/internal/initializr"
)

func wizardMetadata() initializr.Metadata {
	return initializr.Metadata{
		GroupID:     initializr.TextCapability{Default: "com.example"},
		ArtifactID:  initializr.TextCapability{Default: "demo"},
		PackageName: initializr.TextCapability{Default: "com.example.demo"},
		Type: initializr.SelectCapability{Default: "maven-project", Values: []initializr.Value{
			{ID: "maven-project", Name: "Maven", Action: "/starter.zip", Tags: map[string]string{"format": "project"}},
		}},
		Language:    initializr.SelectCapability{Default: "java", Values: []initializr.Value{{ID: "java", Name: "Java"}}},
		Packaging:   initializr.SelectCapability{Default: "jar", Values: []initializr.Value{{ID: "jar", Name: "Jar"}}},
		JavaVersion: initializr.SelectCapability{Default: "17", Values: []initializr.Value{{ID: "17", Name: "17"}}},
		BootVersion: initializr.SelectCapability{Default: "4", Values: []initializr.Value{{ID: "4", Name: "4"}}},
		Dependencies: initializr.DependencyCapability{Values: []initializr.DependencyGroup{
			{Name: "Web", Values: []initializr.Dependency{{ID: "web", Name: "Web"}}},
		}},
	}
}

func TestRunWizard(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("demo\n" + strings.Repeat("\n", 9) + "web\n\n\ny\n")
	config, err := RunWizard(input, &out, wizardMetadata(), t.TempDir(), Theme{})
	if err != nil {
		t.Fatal(err)
	}
	if config.ArtifactID != "demo" || len(config.Dependencies) != 1 || config.Dependencies[0] != "web" {
		t.Fatalf("unexpected config: %#v", config)
	}
}

func TestRunWizardCancellation(t *testing.T) {
	_, err := RunWizard(strings.NewReader("q\n"), &bytes.Buffer{}, wizardMetadata(), t.TempDir(), Theme{})
	if err != ErrCanceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestDefaultPackageName(t *testing.T) {
	cases := map[string][2]string{
		"com.example.demo":    {"com.example", "demo"},
		"com.example.myapp":   {"com.example", "my-app"},
		"io.acme.myapp":       {"io.acme", "MyApp"},
		"com.example._2fa":    {"com.example", "2fa"},
		"com.example.foo.bar": {"com.example", "foo.bar"},
	}
	for expected, inputs := range cases {
		if got := defaultPackageName(inputs[0], inputs[1]); got != expected {
			t.Errorf("defaultPackageName(%q, %q) = %q, want %q", inputs[0], inputs[1], got, expected)
		}
	}
}

func TestRunWizardDerivedPackageName(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("my-app\ncom.acme\n" + strings.Repeat("\n", 8) + "web\n\n\ny\n")
	config, err := RunWizard(input, &out, wizardMetadata(), t.TempDir(), Theme{})
	if err != nil {
		t.Fatal(err)
	}
	if config.PackageName != "com.acme.myapp" {
		t.Fatalf("unexpected package name: %q, want %q", config.PackageName, "com.acme.myapp")
	}
}

func searchMetadata() initializr.DependencyCapability {
	return initializr.DependencyCapability{Values: []initializr.DependencyGroup{
		{Name: "Web", Values: []initializr.Dependency{
			{ID: "web", Name: "Spring Web", Description: "Build web apps with MVC."},
			{ID: "webflux", Name: "Spring WebFlux", Description: "Reactive web support."},
		}},
		{Name: "SQL", Values: []initializr.Dependency{
			{ID: "data-jpa", Name: "Spring Data JPA", Description: "JPA persistence with Hibernate."},
		}},
	}}
}

func TestChooseDependenciesSearch(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("persistence\nweb\n1,2\n\n")
	dependencies, err := chooseDependencies(NewPrompter(input, &out, Theme{}), searchMetadata())
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"data-jpa", "web", "webflux"}
	if len(dependencies) != len(expected) {
		t.Fatalf("unexpected dependencies: %v", dependencies)
	}
	for i := range expected {
		if dependencies[i] != expected[i] {
			t.Fatalf("unexpected dependencies: %v", dependencies)
		}
	}
}

func TestChooseDependenciesSearchByCategory(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("sql\n\n")
	dependencies, err := chooseDependencies(NewPrompter(input, &out, Theme{}), searchMetadata())
	if err != nil {
		t.Fatal(err)
	}
	if len(dependencies) != 1 || dependencies[0] != "data-jpa" {
		t.Fatalf("unexpected dependencies: %v", dependencies)
	}
}
