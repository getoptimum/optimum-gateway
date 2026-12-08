package topics_keeper_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	commonio "github.com/getoptimum/optimum-common/pkg/io"
	"github.com/getoptimum/optimum-gateway/pkg/service/mum_p2p/topics_keeper"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

const topicsDumpFile = "topics.dump"

func TestNewServiceWithMissingFileStartsEmpty(t *testing.T) {
	svc, _ := newService(t, t.TempDir())
	require.Empty(t, svc.GetAllTopics())
}

func TestNewServiceLoadsPersistedTopics(t *testing.T) {
	dir := t.TempDir()
	writeTopicsDump(t, dir, []string{"topic-a", "", "   ", "topic-b"})

	svc, _ := newService(t, dir)

	require.ElementsMatch(t, []string{"topic-a", "topic-b"}, svc.GetAllTopics())
}

func TestAddTopicPersistsTopics(t *testing.T) {
	dir := t.TempDir()
	svc, _ := newService(t, dir)

	svc.AddTopic("topic-c")
	svc.AddTopic("topic-d")

	require.Eventually(t, func() bool {
		topics, ok := tryReadTopicsDump(t, dir)
		return ok && len(topics) == 2 && containsAll(topics, "topic-c", "topic-d")
	}, 5*time.Second, 20*time.Millisecond)
}

func TestRemoveTopicPersistsTopics(t *testing.T) {
	dir := t.TempDir()
	writeTopicsDump(t, dir, []string{"topic-e", "topic-f"})

	svc, _ := newService(t, dir)
	svc.RemoveTopic("topic-e")

	require.Eventually(t, func() bool {
		topics, ok := tryReadTopicsDump(t, dir)
		return ok && len(topics) == 1 && topics[0] == "topic-f"
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, []string{"topic-f"}, svc.GetAllTopics())
}

func TestDumpDataWritesCurrentTopics(t *testing.T) {
	dir := t.TempDir()
	svc, stop := newService(t, dir)
	stop() // stop async persist; this test exercises DumpData directly

	svc.AddTopic("topic-g")
	svc.AddTopic("topic-h")
	svc.DumpData()

	require.ElementsMatch(t, []string{"topic-g", "topic-h"}, readTopicsDump(t, dir))
}

// newService starts a keeper on dir. The returned stop cancels its context and
// waits for the persist loop to exit; cleanup calls it too. Create dir before
// calling, so the temp dir is removed only after the last write.
func newService(t *testing.T, dir string) (svc *topics_keeper.Service, stop func()) {
	t.Helper()

	cnt := test_utils.GetClean(t)
	ctx, cancel := context.WithCancel(cnt.Ctx)
	svc = topics_keeper.NewService(ctx, cnt.Log, dir)
	stop = func() {
		cancel()
		<-svc.PersistDone()
	}
	t.Cleanup(stop)
	return svc, stop
}

func writeTopicsDump(t *testing.T, dir string, topics []string) {
	t.Helper()

	data, err := json.Marshal(topics)
	require.NoError(t, err)
	require.NoError(t, commonio.AtomicallySaveToFile(filepath.Join(dir, topicsDumpFile), data))
}

func readTopicsDump(t *testing.T, dir string) []string {
	t.Helper()

	data, err := commonio.LoadFromFile(filepath.Join(dir, topicsDumpFile))
	require.NoError(t, err)

	var topics []string
	require.NoError(t, json.Unmarshal(data, &topics))
	return topics
}

func tryReadTopicsDump(t *testing.T, dir string) ([]string, bool) {
	t.Helper()

	data, err := commonio.LoadFromFile(filepath.Join(dir, topicsDumpFile))
	if err != nil {
		return nil, false
	}

	var topics []string
	require.NoError(t, json.Unmarshal(data, &topics))
	return topics, true
}

func containsAll(items []string, expected ...string) bool {
	set := make(map[string]struct{}, len(items))
	for _, item := range items {
		set[item] = struct{}{}
	}
	for _, item := range expected {
		if _, ok := set[item]; !ok {
			return false
		}
	}
	return true
}
