package config

import (
	"reflect"
	"testing"
)

// TestParseDotEnv 验证 .env 解析：BOM、CRLF、注释行、引号去除、非法行跳过。
func TestParseDotEnv(t *testing.T) {
	input := "\uFEFF# 注释行\r\nMONITOR_POSTGRES_PASSWORD=\"p@ss w\"\r\n\r\n" +
		"MONITOR_INFLUX_TOKEN='tok#en'\n" +
		"没有等号的行\n" +
		"=空键名\n" +
		"  MONITOR_COLLECTOR_ADMIN_TOKEN = tok 123 \n"
	var got []string
	parseDotEnv([]byte(input), func(key, value string) {
		got = append(got, key+"="+value)
	})
	want := []string{
		"MONITOR_POSTGRES_PASSWORD=p@ss w",
		"MONITOR_INFLUX_TOKEN=tok#en",
		"MONITOR_COLLECTOR_ADMIN_TOKEN=tok 123",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed = %v, want %v", got, want)
	}
}
