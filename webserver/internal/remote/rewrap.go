package remote

import (
	"bytes"
	"fmt"
	"regexp"

	"gorm.io/gorm"
)

// identifierPattern 约束传入 SQL 的表名与列名（小写字母 / 数字 / 下划线）。
// 调用方都是包内常量，这层校验只是杜绝把任意字符串拼进语句的可能。
var identifierPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// RewrapSecret 把 legacyKey 加密的密文改用 key 重新封装。
//
// 参数 Parameters:
//   - key ([]byte): 当前主密钥（32 字节）。
//   - legacyKey ([]byte): 历史主密钥（32 字节）。
//   - encoded (string): 库中密文（EncryptSecret 的输出）。
//
// 返回 Returns:
//   - encoded (string): 需要写回的新密文；无需改写时为原密文。
//   - rewrapped (bool): 是否发生了改写。
//   - err (error): 重新加密失败时返回非 nil。
func RewrapSecret(key, legacyKey []byte, encoded string) (string, bool, error) {
	if _, err := DecryptSecret(key, encoded); err == nil {
		// 已是当前密钥封装，不动。
		return encoded, false, nil
	}
	plain, err := DecryptSecret(legacyKey, encoded)
	if err != nil {
		// 两个密钥都解不开：原样保留，交由用户重新录入。
		return encoded, false, nil
	}
	rewrapped, err := EncryptSecret(key, plain)
	if err != nil {
		return encoded, false, err
	}
	return rewrapped, true, nil
}

// RewrapLegacyCiphers 把 table.column 里仍用 legacyKey 加密的密文改用 key 重新加密。
//
// 背景：历史版本在 remote.secret_key 留空时回退用 jwt.secret 派生凭据主密钥；安全整改
// 取消了该回退并更换主密钥，整改前保存的凭据（AI 服务商 API Key、SSH/RDP 密码等）
// 就此解不开，表现为「cipher: message authentication failed」。旧密钥已知时不必让用户
// 逐个重新录入：启动时用旧密钥解开、换新密钥封回去即可。当前密钥能解开的行、两个密钥
// 都解不开的行都原样保留。
//
// 参数 Parameters:
//   - db (*gorm.DB): 目标表所在的库会话。
//   - key ([]byte): 当前主密钥（32 字节）。
//   - legacyKey ([]byte): 历史主密钥（32 字节）；与当前密钥相同时不做任何事。
//   - table (string): 表名。
//   - column (string): 存放密文的列名；表须有数值型 id 主键。
//
// 返回 Returns:
//   - rewrapped (int): 成功改写的行数。
//   - err (error): 表名 / 列名非法，或读写数据库失败时返回非 nil。
func RewrapLegacyCiphers(db *gorm.DB, key, legacyKey []byte, table, column string) (int, error) {
	if db == nil || len(key) != 32 || len(legacyKey) != 32 || bytes.Equal(key, legacyKey) {
		return 0, nil
	}
	if !identifierPattern.MatchString(table) || !identifierPattern.MatchString(column) {
		return 0, fmt.Errorf("rewrap: 非法的表名或列名 %s.%s", table, column)
	}
	var rows []struct {
		// ID 主键。
		ID uint `gorm:"column:id"`
		// Value 密文列的别名，避免按列名反射。
		Value string `gorm:"column:cipher_text"`
	}
	if err := db.Table(table).
		Select("id, " + column + " AS cipher_text").
		Where(column + " <> ''").
		Find(&rows).Error; err != nil {
		return 0, err
	}
	rewrapped := 0
	for _, row := range rows {
		cipherText, ok, err := RewrapSecret(key, legacyKey, row.Value)
		if err != nil {
			return rewrapped, err
		}
		if !ok {
			continue
		}
		if err := db.Table(table).Where("id = ?", row.ID).Update(column, cipherText).Error; err != nil {
			return rewrapped, err
		}
		rewrapped++
	}
	return rewrapped, nil
}
