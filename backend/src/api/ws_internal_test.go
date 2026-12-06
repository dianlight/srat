package api

import (
	"context"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/mock"
)

// TestFlushQueuedRepairCommandsHandlesSendError covers the error path when the
// helo connection cannot be written (for example because it already went away).
func TestFlushQueuedRepairCommandsHandlesSendError(t *testing.T) {
	ctrl := mock.NewMockController(t)
	mockRepair := mock.Mock[service.RepairServiceInterface](ctrl)
	mock.When(mockRepair.FlushQueuedCommands()).ThenReturn([]dto.RepairCommandMessage{{RepairID: "disk_space_low"}})

	handler := &WebSocketHandler{ctx: context.Background(), repairService: mockRepair}
	// A sender without a connection fails; the handler must swallow the error.
	handler.flushQueuedRepairCommands(&WsMessageSender{})
}
