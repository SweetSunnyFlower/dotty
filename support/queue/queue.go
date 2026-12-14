package queue

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"go.laravel.com/db"
)

const (
	retryLimit    = 2
	retryDelay    = 5
	retryBackoff  = true
	retryDelayMax = 60
	expireSeconds = 15 * 60
	deleteSeconds = 7 * 24 * 60 * 60
	heartbeat     = 30
)

type Options struct {
	IdempotencyKey string
	GroupID        string
}

type Job struct {
	ID            string                  `db:"id"`
	Name          string                  `db:"name"`
	Data          db.JSON[map[string]any] `db:"data"`
	RetryCount    int                     `db:"retry_count"`
	RetryLimit    int                     `db:"retry_limit"`
	RetryDelay    int                     `db:"retry_delay"`
	RetryBackoff  bool                    `db:"retry_backoff"`
	RetryDelayMax *int                    `db:"retry_delay_max"`
	ExpireSeconds int                     `db:"expire_seconds"`
	GroupID       *string                 `db:"group_id"`
	SingletonKey  *string                 `db:"singleton_key"`
}

type Client struct{}

func New() *Client {
	return &Client{}
}

func (c *Client) Enqueue(ctx context.Context, name string, data any, options Options) (string, error) {
	if options.IdempotencyKey != "" {
		existing, err := db.Select[string](ctx,
			`select id::text from pgboss.job
			 where name = ? and singleton_key = ? and state in ('created', 'retry', 'active')
			 order by created_on asc limit 1`,
			name, options.IdempotencyKey,
		)
		if err != nil {
			return "", err
		}
		if len(existing) > 0 {
			return existing[0], nil
		}
	}

	var singletonKey any
	if options.IdempotencyKey != "" {
		singletonKey = options.IdempotencyKey
	}
	var groupID any
	if options.GroupID != "" {
		groupID = options.GroupID
	}

	ids, err := db.Select[string](ctx,
		`insert into pgboss.job (
		   id, name, data, priority, start_after, created_on, singleton_key, group_id,
		   expire_seconds, deletion_seconds, keep_until, retry_limit, retry_delay,
		   retry_backoff, retry_delay_max, policy, dead_letter, heartbeat_seconds
		 )
		 select
		   gen_random_uuid(), ?, cast(? as jsonb), 0, clock_timestamp(), clock_timestamp(), ?, ?,
		   ?, ?, clock_timestamp() + (? * interval '1 second'), ?, ?, ?, ?, q.policy, q.dead_letter, ?
		 from pgboss.queue q
		 where q.name = ?
		 on conflict do nothing
		 returning id::text`,
		name,
		db.NewJSON(data),
		singletonKey,
		groupID,
		expireSeconds,
		deleteSeconds,
		deleteSeconds,
		retryLimit,
		retryDelay,
		retryBackoff,
		retryDelayMax,
		heartbeat,
		name,
	)
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

func (c *Client) Claim(ctx context.Context, name string) (*Job, error) {
	jobs, err := db.Select[Job](ctx,
		`with candidate as (
		   select j.name, j.id
		   from pgboss.job j
		   where j.name = ?
		     and j.state in ('created', 'retry')
		     and j.start_after <= clock_timestamp()
		     and not j.blocked
		     and (
		       j.group_id is null
		       or not exists (
		         select 1 from pgboss.job active
		         where active.name = j.name
		           and active.state = 'active'
		           and active.group_id = j.group_id
		           and active.id <> j.id
		       )
		     )
		   order by j.priority desc, j.created_on asc, j.id asc
		   for update of j skip locked
		   limit 1
		 )
		 update pgboss.job j
		 set state = 'active', started_on = now(), heartbeat_on = now()
		 from candidate c
		 where j.name = c.name and j.id = c.id
		 returning j.id::text, j.name, j.data, j.retry_count, j.retry_limit,
		           j.retry_delay, j.retry_backoff, j.retry_delay_max,
		           j.expire_seconds, j.group_id, j.singleton_key`,
		name,
	)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, nil
	}
	return &jobs[0], nil
}

func (c *Client) Heartbeat(ctx context.Context, job Job) {
	ticker := time.NewTicker(heartbeat * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = db.Exec(ctx,
				`update pgboss.job set heartbeat_on = now()
				 where name = ? and id = cast(? as uuid) and state = 'active'`,
				job.Name, job.ID,
			)
		}
	}
}

func (c *Client) RecoverExpired(ctx context.Context, name string) (int64, error) {
	result, err := db.Exec(ctx,
		`update pgboss.job
		 set state = case when retry_count < retry_limit then cast('retry' as pgboss.job_state)
		                  else cast('failed' as pgboss.job_state) end,
		     retry_count = case when retry_count < retry_limit then retry_count + 1 else retry_count end,
		     start_after = clock_timestamp(),
		     started_on = null,
		     completed_on = case when retry_count < retry_limit then completed_on else clock_timestamp() end,
		     heartbeat_on = null,
		     output = cast('{"error":"job expired"}' as jsonb)
		 where name = ?
		   and state = 'active'
		   and (
		     (heartbeat_on is not null and heartbeat_seconds is not null
		      and heartbeat_on + (heartbeat_seconds * interval '1 second') < clock_timestamp())
		     or
		     (heartbeat_on is null and started_on is not null
		      and started_on + (expire_seconds * interval '1 second') < clock_timestamp())
		   )`,
		name,
	)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (c *Client) Complete(ctx context.Context, job Job, output any) error {
	_, err := db.Exec(ctx,
		`update pgboss.job
		 set state = 'completed', completed_on = now(), heartbeat_on = null,
		     output = cast(? as jsonb)
		 where name = ? and id = cast(? as uuid) and state = 'active'`,
		db.NewJSON(output), job.Name, job.ID,
	)
	if err != nil {
		return fmt.Errorf("queue: complete %s: %w", job.ID, err)
	}
	return nil
}

func (c *Client) Fail(ctx context.Context, job Job, output any) error {
	if job.RetryCount < job.RetryLimit {
		delay := retryDelay
		if job.RetryBackoff {
			exponent := math.Min(16, float64(job.RetryCount+1))
			delay = max(job.RetryDelay, 1) * int(math.Pow(2, exponent))
			limit := retryDelayMax
			if job.RetryDelayMax != nil {
				limit = *job.RetryDelayMax
			}
			delay = min(limit, delay)
		}
		_, err := db.Exec(ctx,
			`update pgboss.job
			 set state = 'retry', retry_count = retry_count + 1,
			     start_after = clock_timestamp() + (? * interval '1 second'),
			     started_on = null, heartbeat_on = null,
			     output = cast(? as jsonb)
			 where name = ? and id = cast(? as uuid) and state = 'active'`,
			max(delay, 1), db.NewJSON(output), job.Name, job.ID,
		)
		if err != nil {
			return fmt.Errorf("queue: retry %s: %w", job.ID, err)
		}
		return nil
	}

	_, err := db.Exec(ctx,
		`update pgboss.job
		 set state = 'failed', completed_on = now(), heartbeat_on = null,
		     output = cast(? as jsonb)
		 where name = ? and id = cast(? as uuid) and state = 'active'`,
		db.NewJSON(output), job.Name, job.ID,
	)
	if err != nil {
		return fmt.Errorf("queue: fail %s: %w", job.ID, err)
	}
	return nil
}

func IsNotFound(err error) bool {
	var target *db.NotFoundError
	return errors.As(err, &target)
}
