package collector

import (
	"testing"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// TestControlMessageRoutingIDs 验证控制消息的 session_id / request_id 提取。
func TestControlMessageRoutingIDs(t *testing.T) {
	opened := &collectorv1.ControlMessage{Payload: &collectorv1.ControlMessage_Opened{Opened: &collectorv1.ControlOpened{SessionId: "s1"}}}
	if got := controlMessageSessionID(opened); got != "s1" {
		t.Fatalf("opened session = %q", got)
	}
	execResult := &collectorv1.ControlMessage{Payload: &collectorv1.ControlMessage_ExecResult{ExecResult: &collectorv1.ControlExecResult{RequestId: "r1"}}}
	if got := controlMessageRequestID(execResult); got != "r1" {
		t.Fatalf("exec_result request = %q", got)
	}
	fsResult := &collectorv1.ControlMessage{Payload: &collectorv1.ControlMessage_FsResult{FsResult: &collectorv1.ControlFSResult{RequestId: "r2"}}}
	if got := controlMessageRequestID(fsResult); got != "r2" {
		t.Fatalf("fs_result request = %q", got)
	}
	data := &collectorv1.ControlMessage{Payload: &collectorv1.ControlMessage_Data{Data: &collectorv1.ControlData{SessionId: "s2"}}}
	if got := controlMessageSessionID(data); got != "s2" {
		t.Fatalf("data session = %q", got)
	}
}
