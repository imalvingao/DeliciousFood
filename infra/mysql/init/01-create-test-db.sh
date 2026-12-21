#!/bin/sh
# 首次初始化 MySQL 数据卷时执行：创建集成测试库 <MYSQL_DATABASE>_test 并授权给 MYSQL_USER。
# 测试数据统一 TEST_ 前缀、独立测试库，避免污染开发/生产种子（已确认口径 4）。
set -eu

TEST_DB="${MYSQL_DATABASE}_test"

mysql -uroot -p"${MYSQL_ROOT_PASSWORD}" <<-EOSQL
	CREATE DATABASE IF NOT EXISTS \`${TEST_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
	GRANT ALL PRIVILEGES ON \`${TEST_DB}\`.* TO '${MYSQL_USER}'@'%';
	FLUSH PRIVILEGES;
EOSQL
