package generator

import (
	"errors"
	"sync"
	"time"
)

const (
	// 机器 ID 占用的位数，默认位 10,即支持最大 1023台 id 服务器运行而不冲突
	// 为减少 js 影响，该为 5，即支持最大 31台 id 服务器运行而不冲突
	machineIDBits uint64 = 5
	// 序列号占用的位数，默认为 12，每毫秒并发生成4095个 id
	// 为减少 js 影响，该为 6，每毫秒并发生成63个 id
	sequenceBits uint64 = 6
	// 时间戳左移位数 = 机器 ID 位数 + 序列号位数
	timestampLeftShift uint64 = machineIDBits + sequenceBits
	// 最大机器 ID
	maxMachineID uint64 = (1 << machineIDBits) - 1
	// 最大序列号
	maxSequence uint64 = (1 << sequenceBits) - 1
)

// Snowflake 是雪花算法生成器
type Snowflake struct {
	machineID     uint64
	epoch         uint64
	sequence      uint64
	lastTimestamp uint64
	lock          sync.Mutex
}

// NewSnowflake 创建一个新的 Snowflake 实例
func NewSnowflake(machineID, epoch uint64) (*Snowflake, error) {
	if machineID > maxMachineID {
		return nil, errors.New("machine ID out of range")
	}
	return &Snowflake{
		machineID:     machineID,
		epoch:         epoch,
		sequence:      0,
		lastTimestamp: 0,
	}, nil
}

// GenerateID 生成唯一 ID
func (sf *Snowflake) GenerateID() (uint64, error) {
	sf.lock.Lock()
	defer sf.lock.Unlock()

	// 获取当前时间戳（毫秒）
	timestamp := uint64(time.Now().UnixMilli())

	// 如果当前时间戳小于上次生成 ID 的时间戳，说明发生了时钟回拨
	if timestamp < sf.lastTimestamp {
		return 0, errors.New("clock moved backwards")
	}

	// 如果时间戳与上次相同，则增加序列号
	if timestamp == sf.lastTimestamp {
		sf.sequence = (sf.sequence + 1) & maxSequence
		if sf.sequence == 0 {
			// 序列号溢出，等待下一毫秒
			for timestamp <= sf.lastTimestamp {
				timestamp = uint64(time.Now().UnixMilli())
			}
		}
	} else {
		// 如果时间戳不同，重置序列号
		sf.sequence = 0
	}

	// 更新上次生成 ID 的时间戳
	sf.lastTimestamp = timestamp

	// 生成唯一 ID
	id := ((timestamp - sf.epoch) << timestampLeftShift) | (sf.machineID << sequenceBits) | sf.sequence
	return id, nil
}
