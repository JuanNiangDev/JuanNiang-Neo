package service

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
)

var stopWords = func() map[string]bool {
	words := make(map[string]bool)
	for _, word := range strings.Fields("我们 你们 他们 她们 自己 这个 那个 这些 那些 怎么 什么 为什么 怎么样 可以 可能 就是 还是 因为 所以 但是 然后 如果 不是 没有 一个 一下 这样 那样 时候 觉得 哈哈 哈哈哈 好的 知道 东西 真的 已经 现在 有点 什么样 感觉 应该 确实 比如 今天 昨天 明天 这里 那里 图片 表情 合并转发 语音 视频 文件 提及 引用 链接 路径") {
		words[word] = true
	}
	return words
}()

func (s *Service) words(raw string) []string {
	clean := CleanText(raw, 1800)
	set := make(map[string]bool)
	// 只统计中文词组，QQ 号、URL、用户名和字母数字凭据不进入词表。
	for _, section := range strings.FieldsFunc(clean, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) {
		for _, word := range s.segmenter.Cut(section, true) {
			length := len([]rune(word))
			if length >= 2 && length <= 16 && !stopWords[word] {
				set[word] = true
			}
		}
	}
	words := make([]string, 0, len(set))
	for word := range set {
		words = append(words, word)
	}
	slices.Sort(words)
	return words
}

// ObserveMessage 以有界队列接收入口去重后的用户消息。
func (s *Service) ObserveMessage(message modules.Message) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.queue <- message:
	default:
		failures.WithLabelValues("message_queue_full").Inc()
	}
}

// RequestSnapshot 异步刷新首次出现或快照过期的会话。
func (s *Service) RequestSnapshot(area models.ChatArea) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.adapter == nil {
		return
	}
	now := time.Now()
	if _, ok := s.pending[area.ID]; ok || now.Before(s.nextRefresh[area.ID]) {
		return
	}
	if len(s.nextRefresh) >= 4096 {
		clear(s.nextRefresh)
	}
	select {
	case s.refreshQueue <- area:
		s.pending[area.ID] = struct{}{}
		s.nextRefresh[area.ID] = now.Add(time.Hour)
	default:
		failures.WithLabelValues("metadata_queue_full").Inc()
	}
}

func (s *Service) consumeMessages() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	batch := make([]modules.Message, 0, 128)
	for {
		select {
		case msg, ok := <-s.queue:
			if !ok {
				s.writeMessages(batch)
				return
			}
			batch = append(batch, msg)
			if len(batch) == cap(batch) {
				s.writeMessages(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			s.writeMessages(batch)
			batch = batch[:0]
		}
	}
}

func (s *Service) writeMessages(batch []modules.Message) {
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	type target struct {
		kind models.AreaType
		id   int64
	}
	areas := make(map[target]*models.ChatArea)
	samples := make([]modules.Sample, 0, len(batch))
	for _, message := range batch {
		key := target{message.AreaType, message.TargetID}
		area, checked := areas[key]
		if !checked {
			var err error
			area, err = s.dao.Areas.GetOrCreate(ctx, key.kind, key.id)
			areas[key] = area
			ReportFailure("resolve_area", err)
			if area != nil {
				s.RequestSnapshot(*area)
			}
		}
		if area == nil {
			failures.WithLabelValues("message_dropped").Inc()
			continue
		}
		at := message.At
		if at.Before(s.cutover.StartedAt) || at.After(message.ReceivedAt.Add(time.Minute)) {
			at = message.ReceivedAt
		}
		message.At = at
		samples = append(samples, modules.Sample{Area: *area, Message: message, Date: s.Day(at), Words: s.words(message.Text)})
	}
	if len(samples) == 0 {
		return
	}
	if err := s.dao.WriteSamples(ctx, samples); err != nil {
		ReportFailure("statistics_write", err)
		failures.WithLabelValues("message_dropped").Add(float64(len(samples)))
	}
}

func (s *Service) rangeDays(now time.Time, days int) (time.Time, string, string) {
	today := now.In(s.location)
	first := today.AddDate(0, 0, 1-days)
	return first, s.Day(first), s.Day(today)
}

func (s *Service) Statistics(ctx context.Context, area models.ChatArea, now time.Time, days int) (modules.Statistics, error) {
	first, start, end := s.rangeDays(now, days)
	out := modules.Statistics{StartedAt: s.cutover.StartedAt, TopMembers: []modules.Member{}, Days: make([]modules.Point, 0, days)}
	rows, err := s.dao.Days(ctx, area.ID, start, end)
	if err != nil {
		return out, err
	}
	counts := make(map[string]modules.Day, len(rows))
	for _, row := range rows {
		counts[row.Date] = row
	}
	cutoverDay := s.Day(s.cutover.StartedAt)
	for n := 0; n < days; n++ {
		date := s.Day(first.AddDate(0, 0, n))
		point := modules.Point{Date: date}
		if date >= cutoverDay {
			count := counts[date]
			point.Messages, point.Tokens = &count.Messages, &count.Tokens
		}
		out.Days = append(out.Days, point)
	}
	if area.AreaType == models.AreaTypeGroup {
		out.TopMembers, err = s.dao.Members(ctx, area.ID, start, end)
	}
	return out, err
}

func (s *Service) WordCloud(ctx context.Context, area string, now time.Time, days int) ([]modules.Word, time.Time, error) {
	_, first, last := s.rangeDays(now, days)
	words, err := s.dao.Words(ctx, area, first, last)
	return words, s.cutover.StartedAt, err
}
