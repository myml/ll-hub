package ostree

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// dedupTmpPrefix 去重时使用的临时文件名前缀
// 与 OSTree 的 "<64位哈希>.<类型>" 命名不冲突，扫描时会被清理
const dedupTmpPrefix = ".dedup-tmp-"

// dedupBucketCount objects 目录按哈希前两位分成 256 个桶
const dedupBucketCount = 256

// DedupStats 一次去重扫描的统计
type DedupStats struct {
	Scanned    int64         // 扫描的对象文件数
	Linked     int64         // 合并成硬链接的对象数
	Errors     int64         // 处理失败的对象数
	SavedBytes int64         // 合并后释放的磁盘空间（估算）
	Duration   time.Duration // 扫描耗时
}

// objectRef 一个已扫描到的对象文件
type objectRef struct {
	path string
	info os.FileInfo
}

// DedupObjects 扫描所有用户仓库的 objects 目录，把重复的对象合并成硬链接。
//
// OSTree 对象以内容哈希命名且内容不可变，所以不同用户仓库中同名的对象文件
// 内容必然相同，直接用硬链接让它们共享同一个 inode 即可，不需要复制、
// 也不需要维护额外的父仓库。
//
// 扫描按哈希前缀分 256 个桶逐桶处理，内存中只保留当前桶的对象路径，
// 避免一次性把全部对象读进内存。
func (m *Manager) DedupObjects() (DedupStats, error) {
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()

	start := time.Now()
	var stats DedupStats

	users, err := m.ListUserRepos()
	if err != nil {
		return stats, err
	}
	// 只有一个仓库时不存在跨仓库重复对象
	if len(users) < 2 {
		stats.Duration = time.Since(start)
		return stats, nil
	}

	for bucket := 0; bucket < dedupBucketCount; bucket++ {
		prefix := fmt.Sprintf("%02x", bucket)
		seen := make(map[string]objectRef, 1024)

		for _, username := range users {
			objectsDir := filepath.Join(m.UserRepoPath(username), "objects", prefix)
			entries, err := os.ReadDir(objectsDir)
			if err != nil {
				// 该用户没有这一前缀的对象
				continue
			}

			for _, entry := range entries {
				name := entry.Name()
				path := filepath.Join(objectsDir, name)

				// 清理上次扫描中断留下的临时链接
				if strings.HasPrefix(name, dedupTmpPrefix) {
					_ = os.Remove(path)
					continue
				}
				if !entry.Type().IsRegular() {
					continue
				}

				info, err := entry.Info()
				if err != nil {
					stats.Errors++
					continue
				}
				stats.Scanned++

				prev, ok := seen[name]
				if !ok {
					seen[name] = objectRef{path: path, info: info}
					continue
				}

				// 已经是同一个 inode（之前已经合并过）
				if os.SameFile(prev.info, info) {
					continue
				}

				// 同名对象大小不同，说明对象已损坏，跳过交给 prune/fsck 处理
				if prev.info.Size() != info.Size() {
					stats.Errors++
					log.Printf("dedup: 对象 %s 与 %s 同名但大小不同，跳过", prev.path, path)
					continue
				}

				if err := replaceWithHardlink(prev.path, path); err != nil {
					stats.Errors++
					log.Printf("dedup: 硬链接 %s -> %s 失败: %v", path, prev.path, err)
					// 以当前文件作为后续代表，避免整桶都失败
					seen[name] = objectRef{path: path, info: info}
					continue
				}

				stats.Linked++
				stats.SavedBytes += info.Size()
			}
		}
	}

	stats.Duration = time.Since(start)
	return stats, nil
}

// replaceWithHardlink 用 src 的硬链接原子替换 dst
//
// 先把 src 链接到同目录的临时文件，再 rename 覆盖 dst，
// 这样 dst 在任意时刻都指向完整对象，不会出现文件缺失窗口。
func replaceWithHardlink(src, dst string) error {
	tmp := filepath.Join(filepath.Dir(dst), dedupTmpPrefix+strconv.Itoa(os.Getpid()))
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Link(src, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// StartDedupLoop 启动后台去重循环，interval <= 0 表示关闭
//
// 启动后先执行一次扫描，之后按 interval 周期性执行。
func (m *Manager) StartDedupLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		log.Printf("objects 去重扫描未启用（DEDUP_SCAN_INTERVAL <= 0）")
		return
	}

	go func() {
		m.runDedupScan()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.runDedupScan()
			}
		}
	}()
}

// runDedupScan 执行一次扫描并输出日志
func (m *Manager) runDedupScan() {
	stats, err := m.DedupObjects()
	if err != nil {
		log.Printf("objects 去重扫描失败: %v", err)
		return
	}
	if stats.Linked > 0 || stats.Errors > 0 {
		log.Printf("objects 去重扫描完成: 扫描 %d 个对象, 合并 %d 个硬链接, 释放 %s, 失败 %d, 耗时 %s",
			stats.Scanned, stats.Linked, formatSize(stats.SavedBytes), stats.Errors, stats.Duration)
	}
}
