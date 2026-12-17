package state

import (
	"fmt"
	"testing"
)

func TestAgentBeforeCreateFillsJSON(t *testing.T) {
	agent := Agent{ID: "a"}
	if err := agent.BeforeCreate(nil); err != nil {
		t.Fatal(err)
	}
	if agent.LabelsJSON != "{}" || agent.ProcessesJSON != "[]" || agent.TemperaturesJSON != "[]" ||
		agent.EventMetricsJSON != "null" || agent.ChangeSourcesJSON != "null" {
		t.Fatalf("got labels=%q processes=%q temps=%q event=%q change=%q",
			agent.LabelsJSON, agent.ProcessesJSON, agent.TemperaturesJSON, agent.EventMetricsJSON, agent.ChangeSourcesJSON)
	}
	agent.LabelsJSON = `{"role":"web"}`
	agent.ProcessesJSON = `[{"pid":1}]`
	agent.EventMetricsJSON = `{"oom_count":0}`
	agent.ChangeSourcesJSON = `{"config":true}`
	if err := agent.BeforeCreate(nil); err != nil {
		t.Fatal(err)
	}
	if agent.LabelsJSON != `{"role":"web"}` || agent.ProcessesJSON != `[{"pid":1}]` ||
		agent.EventMetricsJSON != `{"oom_count":0}` || agent.ChangeSourcesJSON != `{"config":true}` {
		t.Fatal("overwrote existing json")
	}
}

func TestIsUniqueViolation(t *testing.T) {
	if isUniqueViolation(nil) {
		t.Fatal("nil")
	}
	err := fmt.Errorf(`ERROR: duplicate key value violates unique constraint "metric_receipts_pkey" (SQLSTATE 23505)`)
	if !isUniqueViolation(err) {
		t.Fatal(err)
	}
}
