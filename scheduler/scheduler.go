// Package scheduler provides a small retry-aware job runner that can be embedded
// in services needing persisted scheduling semantics.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Repository exposes persistence hooks for fetching pending jobs and recording attempt results.
type Repository interface {
	PendingJobs(ctx context.Context, maxRetries int, now time.Time) ([]Job, error)
	ApplyAttemptResult(ctx context.Context, job Job, update AttemptUpdate) error
}

// ClaimingRepository optionally provides an ownership claim gate before dispatch.
type ClaimingRepository interface {
	ClaimJobForAttempt(ctx context.Context, job Job, attemptedAt time.Time) (bool, error)
}

// Dispatcher performs the effectful work for a job (sending an email, firing an SMS, etc.).
type Dispatcher interface {
	Attempt(ctx context.Context, job Job) (DispatchResult, error)
}

// Job represents a scheduled unit of work alongside metadata the scheduler needs for backoff decisions.
type Job struct {
	ID              string
	ScheduledFor    *time.Time
	RetryCount      int
	LastAttemptedAt time.Time
	Payload         any
}

// DispatchResult carries dispatcher-supplied metadata, including status overrides and provider IDs.
type DispatchResult struct {
	Status            string
	ProviderMessageID string
}

// AttemptUpdate describes the mutation that must be persisted after a dispatch attempt.
type AttemptUpdate struct {
	Status            string
	ProviderMessageID string
	RetryCount        int
	LastAttemptedAt   time.Time
}

// Clock abstracts time acquisition for deterministic tests.
type Clock interface {
	Now() time.Time
}

// Config contains all inputs required to construct a Worker.
type Config struct {
	Repository Repository
	Dispatcher Dispatcher
	Logger     *slog.Logger
	Interval   time.Duration
	MaxRetries int
	// Concurrency is the maximum number of attempts that run at the same time.
	Concurrency   int
	SuccessStatus string
	FailureStatus string
	Clock         Clock
}

type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now().UTC()
}

// Worker orchestrates scheduled retries with exponential backoff and contextual logging.
// It runs up to Config.Concurrency attempts at the same time.
type Worker struct {
	repository    Repository
	dispatcher    Dispatcher
	logger        *slog.Logger
	interval      time.Duration
	maxRetries    int
	concurrency   int
	successStatus string
	failureStatus string
	clock         Clock

	// slots holds one value for each running attempt.
	slots   chan struct{}
	running sync.WaitGroup
	// inFlight holds the IDs of the jobs whose attempts are running.
	inFlightLock sync.Mutex
	inFlight     map[string]struct{}
}

const maxBackoffShift = 20

var errInvalidConfig = errors.New("invalid scheduler config")

// NewWorker validates the configuration and returns a ready-to-run Worker.
func NewWorker(cfg Config) (*Worker, error) {
	if cfg.Repository == nil || cfg.Dispatcher == nil || cfg.Logger == nil {
		return nil, fmt.Errorf("%w: repository, dispatcher, and logger are required", errInvalidConfig)
	}
	if cfg.Interval <= 0 {
		return nil, fmt.Errorf("%w: interval must be positive", errInvalidConfig)
	}
	if cfg.MaxRetries <= 0 {
		return nil, fmt.Errorf("%w: max retries must be positive", errInvalidConfig)
	}
	if cfg.Concurrency <= 0 {
		return nil, fmt.Errorf("%w: concurrency must be positive", errInvalidConfig)
	}
	if cfg.SuccessStatus == "" || cfg.FailureStatus == "" {
		return nil, fmt.Errorf("%w: success and failure statuses are required", errInvalidConfig)
	}
	clock := cfg.Clock
	if clock == nil {
		clock = systemClock{}
	}
	return &Worker{
		repository:    cfg.Repository,
		dispatcher:    cfg.Dispatcher,
		logger:        cfg.Logger,
		interval:      cfg.Interval,
		maxRetries:    cfg.MaxRetries,
		concurrency:   cfg.Concurrency,
		successStatus: cfg.SuccessStatus,
		failureStatus: cfg.FailureStatus,
		clock:         clock,
		slots:         make(chan struct{}, cfg.Concurrency),
		inFlight:      map[string]struct{}{},
	}, nil
}

// Run executes the retry loop until the provided context is canceled.
// Each scan starts due jobs while a slot is free. A job stays out of later
// scans while its attempt runs. After cancellation, Run starts no attempt and
// returns when the running attempts finish.
func (worker *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(worker.interval)
	defer ticker.Stop()

	worker.logger.Info("scheduler_worker_started", "interval", worker.interval, "max_retries", worker.maxRetries, "concurrency", worker.concurrency)
	for {
		select {
		case <-ctx.Done():
			worker.running.Wait()
			worker.logger.Info("scheduler_worker_stopped")
			return
		case <-ticker.C:
			worker.runCycle(ctx)
		}
	}
}

// RunOnce executes a single scheduler cycle and waits until each attempt that
// it started finishes.
func (worker *Worker) RunOnce(ctx context.Context) {
	worker.runCycle(ctx)
	worker.running.Wait()
}

func (worker *Worker) runCycle(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	now := worker.clock.Now()
	pendingJobs, pendingErr := worker.repository.PendingJobs(ctx, worker.maxRetries, now)
	if pendingErr != nil {
		worker.logger.Error("scheduler_pending_jobs_error", "error", pendingErr)
		return
	}

	for _, job := range pendingJobs {
		if ctx.Err() != nil {
			return
		}
		if !worker.shouldAttempt(job, now) || worker.isRunning(job.ID) {
			continue
		}
		select {
		case worker.slots <- struct{}{}:
		default:
			// Every slot is busy. The next scan starts the remaining jobs.
			return
		}
		if !worker.claimJob(ctx, job, now) {
			<-worker.slots
			continue
		}
		worker.startJob(ctx, job, now)
	}
}

// startJob runs the attempt of a claimed job in its own goroutine. The job
// holds a slot until the attempt finishes.
func (worker *Worker) startJob(ctx context.Context, job Job, now time.Time) {
	worker.inFlightLock.Lock()
	worker.inFlight[job.ID] = struct{}{}
	worker.inFlightLock.Unlock()
	worker.running.Add(1)
	go func() {
		defer worker.running.Done()
		worker.executeJob(ctx, job, now)
		worker.inFlightLock.Lock()
		delete(worker.inFlight, job.ID)
		worker.inFlightLock.Unlock()
		<-worker.slots
	}()
}

func (worker *Worker) isRunning(jobID string) bool {
	worker.inFlightLock.Lock()
	defer worker.inFlightLock.Unlock()
	_, running := worker.inFlight[jobID]
	return running
}

func (worker *Worker) shouldAttempt(job Job, now time.Time) bool {
	if job.ScheduledFor != nil && now.Before(job.ScheduledFor.UTC()) {
		return false
	}
	if job.RetryCount <= 0 || job.LastAttemptedAt.IsZero() {
		return true
	}
	shift := job.RetryCount
	if shift > maxBackoffShift {
		shift = maxBackoffShift
	}
	backoff := worker.interval * time.Duration(1<<uint(shift))
	nextAttempt := job.LastAttemptedAt.UTC().Add(backoff)
	return !now.Before(nextAttempt)
}

func (worker *Worker) executeJob(ctx context.Context, job Job, now time.Time) {
	attemptedAt := now.UTC()
	result, dispatchErr := worker.dispatcher.Attempt(ctx, job)

	status := result.Status
	if status == "" {
		if dispatchErr != nil {
			status = worker.failureStatus
		} else {
			status = worker.successStatus
		}
	}

	update := AttemptUpdate{
		Status:            status,
		ProviderMessageID: result.ProviderMessageID,
		RetryCount:        job.RetryCount + 1,
		LastAttemptedAt:   attemptedAt,
	}

	if applyErr := worker.repository.ApplyAttemptResult(ctx, job, update); applyErr != nil {
		worker.logger.Error("scheduler_apply_attempt_error", "job_id", job.ID, "error", applyErr)
	}

	if dispatchErr != nil {
		worker.logger.Error("scheduler_dispatch_error", "job_id", job.ID, "error", dispatchErr)
		return
	}

	worker.logger.Info("scheduler_dispatch_success", "job_id", job.ID, "status", status)
}

func (worker *Worker) claimJob(ctx context.Context, job Job, now time.Time) bool {
	claimingRepository, isClaimingRepository := worker.repository.(ClaimingRepository)
	if !isClaimingRepository {
		return true
	}
	claimed, claimErr := claimingRepository.ClaimJobForAttempt(ctx, job, now.UTC())
	if claimErr != nil {
		worker.logger.Error("scheduler_claim_error", "job_id", job.ID, "error", claimErr)
		return false
	}
	if !claimed {
		worker.logger.Info("scheduler_claim_lost", "job_id", job.ID)
		return false
	}
	return true
}
