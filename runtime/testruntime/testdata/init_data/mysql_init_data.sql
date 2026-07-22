CREATE TABLE all_datatypes (
    tinyint_col TINYINT, 
    smallint_col SMALLINT,
    mediumint_col MEDIUMINT,
    int_col INT,
    bigint_col BIGINT,
    float_col FLOAT,
    double_col DOUBLE,
    decimal_col DECIMAL(10,2),

    char_col CHAR(10),
    varchar_col VARCHAR(255),
    tinytext_col TINYTEXT,
    text_col TEXT,
    mediumtext_col MEDIUMTEXT,
    longtext_col LONGTEXT,

	binary_col BINARY(10),      
    varbinary_col VARBINARY(255),
    tinyblob_col TINYBLOB,
    blob_col BLOB,
    mediumblob_col MEDIUMBLOB,
    longblob_col LONGBLOB,

    enum_col ENUM('small', 'medium', 'large'),
    set_col SET('a', 'b', 'c', 'd'),

    -- Date & Time Data Types
    date_col DATE,
    datetime_col DATETIME,
    timestamp_col TIMESTAMP,
    time_col TIME,
    year_col YEAR,

    -- Special Data Types
    boolean_col BOOLEAN,
    bit_col BIT(1),
    json_col JSON

    -- Commented because does not work as of duckdb 1.4.2
    --
    --
    -- -- Spatial Data Types (For GIS/Geometric Data)
    -- geometry_col GEOMETRY,
    -- -- point_col POINT, clickhouse is throwing error for this column type (clickhouse Nested type Point cannot be inside Nullable type)
    -- linestring_col LINESTRING,
    -- polygon_col POLYGON,
    -- multipoint_col MULTIPOINT,
    -- multilinestring_col MULTILINESTRING,
    -- multipolygon_col MULTIPOLYGON,
    -- geometrycollection_col GEOMETRYCOLLECTION
);


INSERT INTO all_datatypes (
    tinyint_col, smallint_col, mediumint_col, int_col, bigint_col,
    float_col, double_col, decimal_col,
    char_col, varchar_col, tinytext_col, text_col, mediumtext_col, longtext_col,
    binary_col, varbinary_col, tinyblob_col, blob_col, mediumblob_col, longblob_col,
    enum_col, set_col,
    date_col, datetime_col, timestamp_col, time_col, year_col,
    boolean_col, bit_col, json_col
) VALUES 
(
    -- Row 1: All NULL values
    NULL, NULL, NULL, NULL, NULL, 
    NULL, NULL, NULL,
    NULL, NULL, NULL, NULL, NULL, NULL,
    NULL, NULL, NULL, NULL, NULL, NULL,
    NULL, NULL,
    NULL, NULL, NULL, NULL, NULL,
    NULL, NULL, NULL
), 
(
    -- Row 2: Non NUll values
    127, 32767, 8388607, 2147483647, 999999999999999999,
    1.1, 2.2, 3.3,
    'C', 'VarChar', 'Tiny Text', 'Text', 'Medium Text', 'Long text content',
    'Binary', 'VarBinary', 'Tiny Blob', 'Blob', 'Medium Blob', 'Long Blob',
    'medium', 'a,b',
    '2024-02-14', '2025-02-14 12:34:56', '2025-02-14 12:34:56', '12:34:56', 2024,
    1, b'1', '{"key": "value"}'
), 
(
    -- Row 3: All Zero Values
    -- Time'00:00:00' will be scanned as NULL in duckdb. It is likely a bug. TODO: fix this when duckdb fixes it.
    0, 0, 0, 0, 0,
    0.0, 0.0, 0.00,
    '', '', '', '', '', '',
    '', '', '', '', '', '',
    'small', '',
    '1970-01-01', '1970-01-01 00:00:00', NULL, '00:00:00', 1970,
    0, B'0', '{}'
);

-- The following tables are used for runtime/query tests.
CREATE TABLE ad_bids (
    id BIGINT,
    `timestamp` DATETIME(3),
    publisher VARCHAR(255),
    domain VARCHAR(255),
    bid_price DOUBLE
);

LOAD DATA INFILE '/var/lib/mysql-files/AdBids.csv'
INTO TABLE ad_bids
FIELDS TERMINATED BY ',' OPTIONALLY ENCLOSED BY '"'
LINES TERMINATED BY '\n'
IGNORE 1 LINES
(id, @timestamp, @publisher, @domain, bid_price)
SET `timestamp` = STR_TO_DATE(@timestamp, '%Y-%m-%dT%H:%i:%s.%fZ'),
    publisher = NULLIF(@publisher, ''),
    domain = NULLIF(@domain, '');

CREATE TABLE timeseries_year (
    `timestamp` DATETIME,
    clicks DOUBLE,
    device VARCHAR(255),
    publisher VARCHAR(255),
    country VARCHAR(255)
);

INSERT INTO timeseries_year
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 47
)
SELECT TIMESTAMPADD(MONTH, n, '2022-01-01 00:00:00'), 1.0, 'android', 'Google', 'Canada'
FROM seq;

CREATE TABLE timeseries_dst_backwards (
    label VARCHAR(255),
    `timestamp` DATETIME
);

INSERT INTO timeseries_dst_backwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 575
)
SELECT 'continuous', TIMESTAMPADD(MINUTE, n * 10, '2023-11-03 00:00:00')
FROM seq;

INSERT INTO timeseries_dst_backwards VALUES
    ('sparse_hour', '2023-11-05 03:00:00'),
    ('sparse_hour', '2023-11-05 05:00:00'),
    ('sparse_hour', '2023-11-05 07:00:00');

INSERT INTO timeseries_dst_backwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 287
)
SELECT 'sparse_day', TIMESTAMPADD(MINUTE, n * 10, '2023-11-02 00:00:00')
FROM seq;

INSERT INTO timeseries_dst_backwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 113
)
SELECT 'sparse_day', TIMESTAMPADD(MINUTE, n * 10, '2023-11-05 05:00:00')
FROM seq;

CREATE TABLE timeseries_dst_forwards (
    label VARCHAR(255),
    `timestamp` DATETIME
);

INSERT INTO timeseries_dst_forwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 575
)
SELECT 'continuous', TIMESTAMPADD(MINUTE, n * 10, '2023-03-10 00:00:00')
FROM seq;

INSERT INTO timeseries_dst_forwards VALUES
    ('sparse_hour', '2023-03-12 03:00:00'),
    ('sparse_hour', '2023-03-12 05:00:00'),
    ('sparse_hour', '2023-03-12 07:00:00');

INSERT INTO timeseries_dst_forwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 47
)
SELECT 'sparse_day', TIMESTAMPADD(HOUR, n, '2023-03-09 00:00:00')
FROM seq;

INSERT INTO timeseries_dst_forwards
WITH RECURSIVE seq(n) AS (
    SELECT 0
    UNION ALL
    SELECT n + 1 FROM seq WHERE n < 18
)
SELECT 'sparse_day', TIMESTAMPADD(HOUR, n, '2023-03-12 05:00:00')
FROM seq;

CREATE TABLE timeseries_gaps (
    clicks DOUBLE,
    imps INT,
    `time` DATETIME,
    `day` DATE,
    device VARCHAR(255),
    publisher VARCHAR(255),
    domain VARCHAR(255),
    latitude INT,
    country VARCHAR(255)
);

INSERT INTO timeseries_gaps VALUES
    (1.0, 3, '2019-01-01 00:00:00', '2019-01-01', 'android', 'Google', 'google.com', 25, 'Canada'),
    (1.0, 5, '2019-01-03 00:00:00', '2019-01-03', 'iphone', NULL, 'msn.com', NULL, NULL),
    (1.0, 3, '2019-01-06 00:00:00', '2019-01-06', 'iphone', NULL, 'msn.com', NULL, NULL);
