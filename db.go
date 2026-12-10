package main

import (
    "database/sql"
    "errors"
    "log"
    "os"

    "github.com/go-sql-driver/mysql"
)

var db *sql.DB

func connectDB() {
    dsn := os.Getenv("DB_DSN")

    if dsn == "" {
        dsn = "root:@tcp(127.0.0.1:3306)/db_padel?charset=utf8mb4&parseTime=true"
    }

    var err error
    db, err = sql.Open("mysql", dsn)
    if err != nil {
        log.Fatal("Connection failed: ", err)
    }

    if err = db.Ping(); err != nil {
        log.Fatal("Connection failed: ", err)
    }
}

// mysqlErrNo returns the MySQL error number inside err (0 if there is none).
// 1062 = duplicate value in a UNIQUE column
// 1452 = FOREIGN KEY check failed (the parent row does not exist)
func mysqlErrNo(err error) uint16 {
    var me *mysql.MySQLError
    if errors.As(err, &me) {
        return me.Number
    }
    return 0
}