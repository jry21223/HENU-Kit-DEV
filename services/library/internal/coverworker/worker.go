package coverworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// Worker orchestrates periodic narrow-privilege heartbeats, cover-task claim
// polling, lease renewal, bounded local PDF->WebP rendering, staging upload,
// and cloud-verified commit.
type Worker struct {
	cfg       Config
	client    *Client
	renderer  Renderer
	logger    *slog.Logger
	slotsUsed atomic.Int32
}

func NewWorker(cfg Config, client *Client, renderer Renderer, logger *slog.Logger) (*Worker, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if client == nil {
		client = NewClient(cfg, nil, nil, nil)
	}
	if renderer == nil {
		renderer = NewPopplerWebPRenderer()
	}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	return &Worker{
		cfg:      cfg,
		client:   client,
		renderer: renderer,
		logger:   logger,
	}, nil
}

// Run starts the heartbeat loop and continuously polls for cover tasks until
// ctx is cancelled or the node is revoked.
func (w *Worker) Run(ctx context.Context) error {
	if err := w.renderer.CheckTools(ctx); err != nil {
		return fmt.Errorf("renderer preflight failed: %w", err)
	}
	if err := w.client.SendHeartbeat(ctx, 0); err != nil {
		if errors.Is(err, ErrNodeRevoked) {
			w.logger.Error("worker node is revoked; refusing to start")
			return ErrNodeRevoked
		}
		w.logger.Warn("initial heartbeat failed; continuing with retry loop", "error", err.Error())
	}

	defer w.startHeartbeats(ctx)()

	w.logger.Info("cover worker started",
		"node_id", w.cfg.NodeID,
		"node_name", w.cfg.NodeName,
		"process_id", w.cfg.ProcessID,
		"slots_total", w.cfg.SlotsTotal,
	)

	for {
		if ctx.Err() != nil {
			w.logger.Info("cover worker shutting down")
			return nil
		}
		processed, err := w.processOnce(ctx)
		if err != nil {
			if errors.Is(err, ErrNodeRevoked) {
				w.logger.Error("worker node revoked; stopping claim loop")
				return ErrNodeRevoked
			}
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				w.logger.Info("cover worker shutting down")
				return nil
			}
			w.logger.Warn("cover worker cycle failed", "error", err.Error())
		}
		if processed {
			continue
		}
		timer := time.NewTimer(w.cfg.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			w.logger.Info("cover worker shutting down")
			return nil
		case <-timer.C:
		}
	}
}

// ProcessOnce attempts to claim and complete a single cover task.
// It returns processed=false, err=nil when the queue has no claimable task.
func (w *Worker) ProcessOnce(ctx context.Context) (bool, error) {
	defer w.startHeartbeats(ctx)()
	return w.processOnce(ctx)
}

func (w *Worker) startHeartbeats(ctx context.Context) func() {
	hbCtx, stopHB := context.WithCancel(ctx)
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		w.runHeartbeatLoop(hbCtx)
	}()
	return func() {
		stopHB()
		<-hbDone
	}
}

func (w *Worker) processOnce(ctx context.Context) (bool, error) {
	task, err := w.client.ClaimNext(ctx)
	if err != nil {
		return false, err
	}
	if task == nil {
		return false, nil
	}

	w.slotsUsed.Add(1)
	defer func() {
		w.slotsUsed.Add(-1)
		// Immediately report freed capacity so Platform Core allows the next claim
		// without waiting for the next periodic heartbeat tick.
		hbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = w.client.SendHeartbeat(hbCtx, int(w.slotsUsed.Load()))
	}()

	startedAt := time.Now()
	w.logger.Info("cover task claimed",
		"task_id", task.TaskID,
		"attempt", task.Attempt,
		"route_generation", task.RouteGeneration,
		"render_version", task.RenderVersion,
	)

	renewCtx, stopRenew := context.WithCancel(ctx)
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		w.runLeaseRenewer(renewCtx, task)
	}()
	defer func() {
		stopRenew()
		<-renewDone
	}()

	commitReq, execErr := w.executeTask(ctx, task)
	if execErr != nil {
		w.logger.Info("cover task aborted due to shutdown; lease will expire for retry",
			"task_id", task.TaskID,
			"attempt", task.Attempt,
			"error", execErr.Error(),
		)
		return true, execErr
	}
	commitCtx, cancelCommit := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelCommit()
	receipt, commitErr := w.client.Commit(commitCtx, task.TaskID, commitReq)
	if commitErr != nil {
		w.logger.Error("cover task commit failed",
			"task_id", task.TaskID,
			"attempt", task.Attempt,
			"outcome", commitReq.Outcome,
			"error", commitErr.Error(),
		)
		return true, commitErr
	}
	w.logger.Info("cover task committed",
		"task_id", receipt.TaskID,
		"attempt", receipt.Attempt,
		"status", receipt.Status,
		"outcome_reason", receipt.OutcomeReason,
		"cover_bytes", receipt.CoverBytes,
		"cover_width", receipt.CoverWidth,
		"cover_height", receipt.CoverHeight,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return true, nil
}

func (w *Worker) executeTask(ctx context.Context, task *ClaimedTask) (CommitRequest, error) {
	baseCommit := CommitRequest{
		NodeID:          w.cfg.NodeID,
		Attempt:         task.Attempt,
		LeaseToken:      task.LeaseToken,
		RouteGeneration: task.RouteGeneration,
		SourceSHA256:    task.SourceSHA256,
	}

	taskDir, err := os.MkdirTemp(w.cfg.WorkDir, "cover-task-*")
	if err != nil {
		baseCommit.Outcome = "failed"
		baseCommit.Reason = "transient_render_error"
		return baseCommit, nil
	}
	defer func() { _ = os.RemoveAll(taskDir) }()

	pdfPath := filepath.Join(taskDir, "source.pdf")
	dlCtx, cancelDL := context.WithTimeout(ctx, 45*time.Second)
	gotSHA, gotBytes, dlErr := w.client.DownloadSource(dlCtx, task.SourceGrant, pdfPath)
	cancelDL()
	if dlErr != nil {
		if ctx.Err() != nil {
			return CommitRequest{}, ctx.Err()
		}
		baseCommit.Outcome = "failed"
		if errors.Is(dlErr, ErrSourceTooLarge) {
			baseCommit.Reason = "oversized_output"
		} else {
			baseCommit.Reason = "transient_render_error"
		}
		return baseCommit, nil
	}
	if gotSHA != task.SourceSHA256 || (task.SourceGrant.ByteSize > 0 && gotBytes != task.SourceGrant.ByteSize) {
		baseCommit.Outcome = "failed"
		baseCommit.Reason = "input_digest_mismatch"
		return baseCommit, nil
	}

	// Lease renewal does not extend the signed PUT. Reserve the entire upload
	// window and a clock-skew margin before starting the renderer.
	const uploadBudget = 30 * time.Second
	expires, err := time.Parse(time.RFC3339, task.StagingUpload.ExpiresAt)
	uploadDeadline := expires.Add(-5 * time.Second)
	renderDeadline := uploadDeadline.Add(-uploadBudget)
	if err != nil || !time.Now().Before(renderDeadline) {
		baseCommit.Outcome = "failed"
		baseCommit.Reason = "worker_timeout"
		return baseCommit, nil
	}
	if limit := time.Now().Add(w.cfg.RenderTimeout); limit.Before(renderDeadline) {
		renderDeadline = limit
	}
	renderCtx, cancelRender := context.WithDeadline(ctx, renderDeadline)
	webpBytes, renderErr := w.renderer.RenderPDFCover(renderCtx, pdfPath, w.cfg.MaxWidth, w.cfg.WebPQuality)
	if errors.Is(renderCtx.Err(), context.DeadlineExceeded) || !time.Now().Before(renderDeadline) {
		renderErr = ErrRenderTimeout
	}
	cancelRender()
	if renderErr != nil {
		if ctx.Err() != nil {
			return CommitRequest{}, ctx.Err()
		}
		switch {
		case errors.Is(renderErr, ErrBlankFirstPage):
			baseCommit.Outcome = "skipped"
			baseCommit.Reason = "blank_first_page"
		case errors.Is(renderErr, ErrInvalidPDF):
			baseCommit.Outcome = "failed"
			baseCommit.Reason = "invalid_pdf"
		case errors.Is(renderErr, ErrCorruptedPDF):
			baseCommit.Outcome = "failed"
			baseCommit.Reason = "corrupted_pdf"
		case errors.Is(renderErr, ErrOversizedOutput):
			baseCommit.Outcome = "failed"
			baseCommit.Reason = "oversized_output"
		case errors.Is(renderErr, ErrRenderTimeout):
			baseCommit.Outcome = "failed"
			baseCommit.Reason = "worker_timeout"
		default:
			baseCommit.Outcome = "failed"
			baseCommit.Reason = "transient_render_error"
		}
		return baseCommit, nil
	}

	upCtx, cancelUp := context.WithTimeout(ctx, min(uploadBudget, time.Until(uploadDeadline)))
	versionID, upErr := w.client.UploadStaging(upCtx, task.StagingUpload, webpBytes)
	cancelUp()
	if upErr != nil {
		if ctx.Err() != nil {
			return CommitRequest{}, ctx.Err()
		}
		baseCommit.Outcome = "failed"
		baseCommit.Reason = "staging_upload_failed"
		return baseCommit, nil
	}

	coverSum := sha256.Sum256(webpBytes)
	baseCommit.Outcome = "rendered"
	baseCommit.StagingObjectKey = task.StagingUpload.ObjectKey
	baseCommit.StagingObjectVersionID = versionID
	baseCommit.CoverSHA256 = hex.EncodeToString(coverSum[:])
	return baseCommit, nil
}

func (w *Worker) runHeartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(w.cfg.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hbCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := w.client.SendHeartbeat(hbCtx, int(w.slotsUsed.Load()))
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) {
				w.logger.Warn("periodic heartbeat failed", "error", err.Error())
			}
		}
	}
}

func (w *Worker) runLeaseRenewer(ctx context.Context, task *ClaimedTask) {
	interval := time.Duration(w.cfg.LeaseSeconds/2) * time.Second
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			renewCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := w.client.RenewLease(renewCtx, task.TaskID, task.Attempt, task.LeaseToken)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) {
				w.logger.Warn("lease renewal failed", "task_id", task.TaskID, "attempt", task.Attempt, "error", err.Error())
			}
		}
	}
}
