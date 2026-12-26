package app

import (
	"crypto/rand"
	"math/big"
	"time"

	"veriface/internal/domain"
)

// livenessChallengeTTL 是会话内挑战的最长有效时间；实际过期时间不超过会话本身。
const livenessChallengeTTL = 5 * time.Minute

// buildLivenessActions 生成服务端动作序列，洗牌使用密码学随机源。
func buildLivenessActions(actionsCount int) ([]string, error) {
	var shuffleErr error
	actions := domain.BuildLivenessActions(actionsCount, func(pool []string) {
		if shuffleErr != nil {
			return
		}
		shuffleErr = shuffleStrings(pool)
	})
	if shuffleErr != nil {
		return nil, shuffleErr
	}
	return actions, nil
}

func shuffleStrings(items []string) error {
	for i := len(items) - 1; i > 0; i-- {
		value, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return err
		}
		j := int(value.Int64())
		items[i], items[j] = items[j], items[i]
	}
	return nil
}
