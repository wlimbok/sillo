package storer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"github.com/gocraft/dbr/v2"
	"github.com/gocraft/dbr/v2/dialect"
	"github.com/wlimbok/sillo/graph"
)

var _ graph.Storer = (*Mysql)(nil)

// MysqlConfig 定义 MySQL Storer 的连接参数。
// MysqlConfig is the connection configuration of the MySQL Storer.
type MysqlConfig struct {
	Addr string
	User string
	Pwd  string
	DBN  string
}

// Mysql 使用 MySQL 持久化 checkpoint。
// Mysql persists checkpoints in MySQL.
type Mysql struct {
	db  *dbr.Connection
	dbn string
	tbn string
}

// NewMysql 初始化 MySQL checkpoint 表；调用方不再使用时应调用返回值的 Close。
// NewMysql initializes the MySQL checkpoint table. Call Close on the result when it is no longer used.
func NewMysql(cfg MysqlConfig) (storer *Mysql, err error) {
	mysqlCfg := mysql.NewConfig()
	mysqlCfg.Addr = cfg.Addr
	mysqlCfg.User = cfg.User
	mysqlCfg.Passwd = cfg.Pwd
	connector, err := mysql.NewConnector(mysqlCfg)
	if err != nil {
		return nil, err
	}
	mdb := sql.OpenDB(connector)
	initialized := false
	defer func() {
		if !initialized {
			_ = mdb.Close()
		}
	}()
	if err = mdb.Ping(); err != nil {
		return nil, err
	}
	conn, err := mdb.Conn(context.Background())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_, err = conn.ExecContext(context.Background(),
		fmt.Sprintf(`create database if not exists %s character set utf8mb4 collate utf8mb4_general_ci`, cfg.DBN),
	)
	if err != nil {
		return nil, err
	}
	_, err = conn.ExecContext(context.Background(), fmt.Sprintf(`use %s`, cfg.DBN))
	if err != nil {
		return nil, err
	}
	tbn := "graph_run"
	_, err = conn.ExecContext(context.Background(),
		fmt.Sprintf(`create table if not exists %s (
				serial int not null auto_increment comment 'serial',
				checkpoint_id varchar(36) character set utf8mb4 collate utf8mb4_bin not null primary key comment 'ckp',
				graph_id varchar(36) character set utf8mb4 collate utf8mb4_bin not null comment 'graphId',
				thread_id varchar(36) character set utf8mb4 collate utf8mb4_bin not null comment 'threadId',
				run_id varchar(36) character set utf8mb4 collate utf8mb4_bin not null comment 'runId',
				status int not null comment 'status',
				state longtext not null comment 'state',
				shared longtext not null comment 'shared',
				unique key serial (serial),
				index(thread_id)
			)comment='run'`, tbn),
	)
	if err != nil {
		return nil, err
	}
	storer = &Mysql{
		db:  &dbr.Connection{DB: mdb, EventReceiver: &dbr.NullEventReceiver{}, Dialect: dialect.MySQL},
		dbn: cfg.DBN,
		tbn: tbn,
	}
	initialized = true
	return storer, nil
}

func (m *Mysql) Write(ctx context.Context, checkpoint graph.Checkpoint) error {
	if err := ValidateCheckpoint(checkpoint); err != nil {
		return err
	}
	if m == nil || m.db == nil {
		return fmt.Errorf("mysql storer is closed")
	}
	_, err := m.db.NewSession(nil).
		InsertInto(fmt.Sprintf("%s.%s", m.dbn, m.tbn)).
		Columns("checkpoint_id", "graph_id", "thread_id", "run_id", "status", "state", "shared").
		Values(checkpoint.CheckpointId, checkpoint.GraphId, checkpoint.ThreadId, checkpoint.RunId, checkpoint.Status, string(checkpoint.State), string(checkpoint.Shared)).
		ExecContext(ctx)
	if err != nil {
		return fmt.Errorf("write checkpoint %s: %w", checkpoint.CheckpointId, err)
	}
	return nil
}

func (m *Mysql) Read(ctx context.Context, graphId, threadId, checkpointId string) (*graph.Checkpoint, error) {
	if threadId == "" && checkpointId == "" {
		return nil, fmt.Errorf("checkpoint thread id and checkpoint id are empty")
	}
	if m == nil || m.db == nil {
		return nil, fmt.Errorf("mysql storer is closed")
	}
	var checkpoint struct {
		GraphId      string `db:"graph_id"`
		ThreadId     string `db:"thread_id"`
		RunId        string `db:"run_id"`
		CheckpointId string `db:"checkpoint_id"`
		Status       int    `db:"status"`
		State        []byte `db:"state"`
		Shared       []byte `db:"shared"`
	}
	stmt := m.db.NewSession(nil).
		Select("graph_id", "thread_id", "run_id", "checkpoint_id", "status", "state", "shared").
		From(fmt.Sprintf("%s.%s", m.dbn, m.tbn))
	if threadId != "" {
		if checkpointId != "" {
			stmt = stmt.Where(dbr.And(
				dbr.Eq("graph_id", graphId),
				dbr.Eq("thread_id", threadId),
				dbr.Eq("checkpoint_id", checkpointId),
			))
		} else {
			stmt = stmt.Where(dbr.And(
				dbr.Eq("graph_id", graphId),
				dbr.Eq("thread_id", threadId),
			)).OrderDesc("serial")
		}
	} else {
		stmt = stmt.Where(dbr.And(
			dbr.Eq("graph_id", graphId),
			dbr.Eq("checkpoint_id", checkpointId),
		))
	}
	if err := stmt.LoadOneContext(ctx, &checkpoint); err != nil {
		if errors.Is(err, dbr.ErrNotFound) {
			if checkpointId == "" {
				return nil, nil
			}
			return nil, fmt.Errorf("checkpoint not found: %s", checkpointId)
		}
		return nil, fmt.Errorf("read checkpoint: %w", err)
	}
	return &graph.Checkpoint{
		GraphId:      checkpoint.GraphId,
		ThreadId:     checkpoint.ThreadId,
		RunId:        checkpoint.RunId,
		CheckpointId: checkpoint.CheckpointId,
		Status:       checkpoint.Status,
		State:        checkpoint.State,
		Shared:       checkpoint.Shared,
	}, nil
}

func (m *Mysql) Close() error {
	if m == nil || m.db == nil || m.db.DB == nil {
		return nil
	}
	err := m.db.Close()
	m.db = nil
	return err
}
