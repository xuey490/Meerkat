package remote

import "testing"

func TestDockerValidateAndParse(t *testing.T) {
	if err := validateDockerRef("nginx;rm"); err == nil {
		t.Fatal("expected invalid container ref")
	}
	if err := validateDockerRef("vm3-virtual-machine"); err != nil {
		t.Fatalf("valid name rejected: %v", err)
	}
	if err := validateDockerImageRef("grafana/grafana:latest"); err != nil {
		t.Fatalf("valid image rejected: %v", err)
	}
	if err := validateDockerImageRef("evil image"); err == nil {
		t.Fatal("expected invalid image ref")
	}

	ps := parseDockerPS(`{"ID":"63174333d7","Names":"jasqr","Image":"img:latest","State":"running","Status":"Up 4 weeks","Ports":"80/tcp"}`)
	if len(ps) != 1 || ps[0].Name != "jasqr" || ps[0].State != "running" {
		t.Fatalf("parseDockerPS = %+v", ps)
	}

	applyDockerStats(ps, `{"ID":"63174333d7","Name":"jasqr","CPUPerc":"0.12%","MemPerc":"0.4%","MemUsage":"10MiB / 1GiB","NetIO":"1kB / 2kB","BlockIO":"3MiB / 4MiB"}`)
	if ps[0].CPUUsage != 0.12 || ps[0].MemPercent != 0.4 {
		t.Fatalf("stats percent = %+v", ps[0])
	}
	if ps[0].MemUsage != 10*1024*1024 || ps[0].MemLimit != 1024*1024*1024 {
		t.Fatalf("stats memory = %+v", ps[0])
	}

	if parseDockerSize("1.5GiB") != 1.5*1024*1024*1024 {
		t.Fatalf("parseDockerSize GiB failed")
	}
}
