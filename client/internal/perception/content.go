package perception

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
)

// contentStore 持久化「上一次采集的脱敏正文」（路径 → 脱敏后文本）。
//
// 有了它，agent 重启后依然能对文件变更产出 unified diff（否则重启后只有
// 哈希对，说不出改了哪几行）。gzip 压缩后 /etc 全量约 1~2MB，每轮重写可接受。
// 与 OpsMini 的内存缓存语义一致：只存脱敏后的文本，永不落明文。
type contentStore struct {
	path string
}

const maxContentStoreBytes = 64 << 20

// newContentStore 打开正文快照存储。
func newContentStore(dir string) *contentStore {
	return &contentStore{path: filepath.Join(dir, "content.json.gz")}
}

// load 读取正文快照；不存在/损坏返回空表（首轮基线语义）。
func (c *contentStore) load() map[string]string {
	f, err := os.Open(c.path)
	if err != nil {
		return map[string]string{}
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return map[string]string{}
	}
	var m map[string]string
	if err := json.NewDecoder(gz).Decode(&m); err != nil {
		return map[string]string{}
	}
	if m == nil {
		m = map[string]string{}
	}
	return m
}

// save 原子写回正文快照（总量超限的部分只存哈希语义，不存正文）。
func (c *contentStore) save(contents map[string]string, hashOnly map[string]struct{}) {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return
	}
	stripped := make(map[string]string, len(contents))
	total := 0
	for k, v := range contents {
		if _, only := hashOnly[k]; only {
			continue
		}
		total += len(v)
		if total > maxContentStoreBytes {
			continue
		}
		stripped[k] = v
	}
	f, err := os.CreateTemp(filepath.Dir(c.path), "content-*.tmp")
	if err != nil {
		return
	}
	gz := gzip.NewWriter(f)
	if err := json.NewEncoder(gz).Encode(stripped); err == nil {
		_ = gz.Close()
		_ = f.Sync()
	}
	_ = f.Close()
	_ = os.Rename(f.Name(), c.path)
}
