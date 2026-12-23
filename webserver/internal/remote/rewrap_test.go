package remote

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/testutil/pgtest"
)

func TestDecryptSecretFlagsMismatchedKey(t *testing.T) {
	key := DeriveKey("current-master")
	cipherText, err := EncryptSecret(key, "sk-secret")
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := DecryptSecret(key, cipherText); err != nil || plain != "sk-secret" {
		t.Fatalf("DecryptSecret = %q, %v", plain, err)
	}
	_, err = DecryptSecret(DeriveKey("other-master"), cipherText)
	if !errors.Is(err, ErrCipherMismatch) {
		t.Fatalf("密钥不匹配应返回 ErrCipherMismatch, got %v", err)
	}
}

func TestRewrapSecretOnlyRewrapsLegacyCiphertext(t *testing.T) {
	current := DeriveKey("current-master")
	legacy := DeriveKey("legacy-master")

	legacyCipher, err := EncryptSecret(legacy, "sk-api-key")
	if err != nil {
		t.Fatal(err)
	}
	rewrapped, ok, err := RewrapSecret(current, legacy, legacyCipher)
	if err != nil || !ok {
		t.Fatalf("历史密文应被改写, ok=%v err=%v", ok, err)
	}
	if plain, err := DecryptSecret(current, rewrapped); err != nil || plain != "sk-api-key" {
		t.Fatalf("新密文用当前密钥解不出原值: %q, %v", plain, err)
	}

	currentCipher, err := EncryptSecret(current, "sk-api-key")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := RewrapSecret(current, legacy, currentCipher); err != nil || ok || got != currentCipher {
		t.Fatalf("当前密钥封装的密文不应改写: ok=%v err=%v", ok, err)
	}

	unknown, err := EncryptSecret(DeriveKey("unknown-master"), "sk-api-key")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := RewrapSecret(current, legacy, unknown); err != nil || ok || got != unknown {
		t.Fatalf("两个密钥都解不开时应原样保留: ok=%v err=%v", ok, err)
	}
}

func TestRewrapLegacyCiphersMigratesOnlyLegacyRows(t *testing.T) {
	if testing.Short() {
		t.Skip("需要 PostgreSQL")
	}
	db := pgtest.Open(t)
	type secretRow struct {
		// ID 主键。
		ID uint `gorm:"primaryKey"`
		// Cipher 密文列。
		Cipher string `gorm:"column:cipher_text"`
	}
	if err := db.Exec("CREATE TABLE rewrap_probe (id bigserial primary key, cipher_text text not null default '')").Error; err != nil {
		t.Fatal(err)
	}
	current := DeriveKey("current-master")
	legacy := DeriveKey("legacy-master")
	legacyCipher, _ := EncryptSecret(legacy, "legacy")
	currentCipher, _ := EncryptSecret(current, "current")
	unknownCipher, _ := EncryptSecret(DeriveKey("unknown"), "unknown")
	for _, value := range []string{legacyCipher, currentCipher, unknownCipher, ""} {
		if err := db.Exec("INSERT INTO rewrap_probe (cipher_text) VALUES (?)", value).Error; err != nil {
			t.Fatal(err)
		}
	}

	rewrapped, err := RewrapLegacyCiphers(db, current, legacy, "rewrap_probe", "cipher_text")
	if err != nil {
		t.Fatal(err)
	}
	if rewrapped != 1 {
		t.Fatalf("应只改写历史密文那一行, got %d", rewrapped)
	}
	var rows []secretRow
	if err := db.Table("rewrap_probe").Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("行数 = %d, want 4", len(rows))
	}
	if plain, err := DecryptSecret(current, rows[0].Cipher); err != nil || plain != "legacy" {
		t.Fatalf("历史密文未迁移到当前密钥: %q, %v", plain, err)
	}
	if rows[1].Cipher != currentCipher || rows[2].Cipher != unknownCipher || rows[3].Cipher != "" {
		t.Fatal("当前密钥封装、未知密钥封装或空密文的行不应被改动")
	}

	// 再跑一遍是幂等的：已迁移的行不再改写。
	if again, err := RewrapLegacyCiphers(db, current, legacy, "rewrap_probe", "cipher_text"); err != nil || again != 0 {
		t.Fatalf("重复迁移应无改动, got %d, %v", again, err)
	}
}

func TestRewrapLegacyCiphersRejectsUnsafeIdentifiers(t *testing.T) {
	// 非法标识符在访问数据库之前就被拒绝，这里用空的会话占位即可。
	var unused *gorm.DB
	if _, err := RewrapLegacyCiphers(&gorm.DB{}, DeriveKey("a"), DeriveKey("b"), "rewrap_probe; drop table x", "cipher_text"); err == nil {
		t.Fatal("非法表名应被拒绝")
	}
	if n, err := RewrapLegacyCiphers(unused, DeriveKey("a"), DeriveKey("b"), "t", "c"); n != 0 || err != nil {
		t.Fatal("库会话为空时不应做任何事")
	}
	if n, err := RewrapLegacyCiphers(&gorm.DB{}, DeriveKey("same"), DeriveKey("same"), "t", "c"); n != 0 || err != nil {
		t.Fatal("新旧密钥相同时不应做任何事")
	}
}
