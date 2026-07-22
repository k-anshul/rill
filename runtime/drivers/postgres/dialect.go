package postgres

import (
	"fmt"
	"strings"
	"time"

	runtimev1 "github.com/rilldata/rill/proto/gen/rill/runtime/v1"
	"github.com/rilldata/rill/runtime/drivers"
	"github.com/rilldata/rill/runtime/pkg/timeutil"
)

type dialect struct {
	drivers.BaseDialect
}

var DialectPostgres drivers.Dialect = func() drivers.Dialect {
	d := &dialect{}
	d.BaseDialect = drivers.NewBaseDialect(drivers.DialectNamePostgres, drivers.DoubleQuotesEscapeIdentifier, drivers.DoubleQuotesEscapeIdentifier)
	return d
}()

// EscapeTable ignores db because a Postgres connection can only query its current database.
func (d *dialect) EscapeTable(_, schema, table string) string {
	return d.BaseDialect.EscapeTable("", schema, table)
}

func (d *dialect) AnyValueExpression(expr string) string {
	// ANY_VALUE was only added in Postgres 16. MIN provides the same deterministic representative value for the places where the metrics executor needs it.
	return fmt.Sprintf("MIN(%s)", expr)
}

func (d *dialect) SafeDivideExpression(numExpr, denExpr string) string {
	return fmt.Sprintf("(%s)::DOUBLE PRECISION / NULLIF((%s)::DOUBLE PRECISION, 0)", numExpr, denExpr)
}

func (d *dialect) OrderByExpression(name string, desc bool) string {
	return d.BaseDialect.OrderByExpression(name, desc) + " NULLS LAST"
}

func (d *dialect) OrderByAliasExpression(name string, desc bool) string {
	return d.BaseDialect.OrderByAliasExpression(name, desc) + " NULLS LAST"
}

func (d *dialect) JoinOnExpression(lhs, rhs string) string {
	// Postgres does not support IS NOT DISTINCT FROM as the condition of a FULL JOIN.
	return fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '__rill_null__') = COALESCE(CAST(%s AS TEXT), '__rill_null__')", lhs, rhs)
}

func (d *dialect) DateTruncExpr(dim *runtimev1.MetricsViewSpec_Dimension, grain runtimev1.TimeGrain, tz string, firstDayOfWeek, firstMonthOfYear int) (string, error) {
	if tz == "UTC" || tz == "Etc/UTC" {
		tz = ""
	}
	if tz != "" {
		_, err := time.LoadLocation(tz)
		if err != nil {
			return "", fmt.Errorf("invalid time zone %q: %w", tz, err)
		}
	}

	var expr string
	if dim.Expression != "" {
		expr = fmt.Sprintf("(%s)", dim.Expression)
	} else {
		expr = d.EscapeIdentifier(dim.Column)
	}
	if dim.DataType != nil && dim.DataType.Code == runtimev1.Type_CODE_DATE {
		expr = fmt.Sprintf("CAST(%s AS TIMESTAMP)", expr)
	}

	var shift string
	if grain == runtimev1.TimeGrain_TIME_GRAIN_WEEK && firstDayOfWeek > 1 {
		shift = fmt.Sprintf("%d DAY", 8-firstDayOfWeek)
	} else if grain == runtimev1.TimeGrain_TIME_GRAIN_YEAR && firstMonthOfYear > 1 {
		shift = fmt.Sprintf("%d MONTH", 13-firstMonthOfYear)
	}

	specifier := d.ConvertToDateTruncSpecifier(grain)
	if tz != "" && shift == "" {
		// The timezone-aware overload preserves the UTC offset when truncating an instant during an ambiguous DST hour.
		return fmt.Sprintf("DATE_TRUNC('%s', %s AT TIME ZONE 'UTC', '%s') AT TIME ZONE 'UTC'", specifier, expr, tz), nil
	}

	localExpr := expr
	if tz != "" {
		// Metrics timestamps are represented as UTC timestamps without a time zone.
		// Convert to local wall-clock time before applying custom calendar offsets.
		localExpr = fmt.Sprintf("(%s AT TIME ZONE 'UTC') AT TIME ZONE '%s'", expr, tz)
	}
	if shift != "" {
		localExpr = fmt.Sprintf("(%s + INTERVAL '%s')", localExpr, shift)
	}

	result := fmt.Sprintf("DATE_TRUNC('%s', %s)", specifier, localExpr)
	if shift != "" {
		result = fmt.Sprintf("(%s - INTERVAL '%s')", result, shift)
	}
	if tz != "" {
		result = fmt.Sprintf("((%s) AT TIME ZONE '%s') AT TIME ZONE 'UTC'", result, tz)
	}
	return result, nil
}

func (d *dialect) DateDiff(grain runtimev1.TimeGrain, t1, t2 time.Time) (string, error) {
	start := fmt.Sprintf("CAST('%s' AS TIMESTAMP)", t1.Format(time.RFC3339))
	end := fmt.Sprintf("CAST('%s' AS TIMESTAMP)", t2.Format(time.RFC3339))
	diff := fmt.Sprintf("(%s - %s)", end, start)

	switch grain {
	case runtimev1.TimeGrain_TIME_GRAIN_MILLISECOND:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s) * 1000", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_SECOND:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s)", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_MINUTE:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s) / 60", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_HOUR:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s) / 3600", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_DAY:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s) / 86400", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_WEEK:
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s) / 604800", diff), nil
	case runtimev1.TimeGrain_TIME_GRAIN_MONTH, runtimev1.TimeGrain_TIME_GRAIN_QUARTER, runtimev1.TimeGrain_TIME_GRAIN_YEAR:
		months := fmt.Sprintf("(EXTRACT(YEAR FROM AGE(%s, %s)) * 12 + EXTRACT(MONTH FROM AGE(%s, %s)))", end, start, end, start)
		if grain == runtimev1.TimeGrain_TIME_GRAIN_QUARTER {
			return fmt.Sprintf("%s / 3", months), nil
		}
		if grain == runtimev1.TimeGrain_TIME_GRAIN_YEAR {
			return fmt.Sprintf("%s / 12", months), nil
		}
		return months, nil
	default:
		return "", fmt.Errorf("unsupported time grain %q", grain.String())
	}
}

func (d *dialect) IntervalSubtract(tsExpr, unitExpr string, grain runtimev1.TimeGrain) (string, error) {
	interval, err := d.intervalForGrain(grain)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("(%s - (%s) * INTERVAL '%s')", tsExpr, unitExpr, interval), nil
}

func (d *dialect) SelectTimeRangeBins(start, end time.Time, grain runtimev1.TimeGrain, alias string, tz *time.Location, firstDay, firstMonth int) (string, []any, error) {
	g := timeutil.TimeGrainFromAPI(grain)
	start = timeutil.TruncateTime(start, g, tz, firstDay, firstMonth)
	startStr := start.Format(time.RFC3339)
	endStr := end.Format(time.RFC3339)

	interval, err := d.intervalForGrain(grain)
	if err != nil {
		return "", nil, err
	}

	switch grain {
	case runtimev1.TimeGrain_TIME_GRAIN_MILLISECOND,
		runtimev1.TimeGrain_TIME_GRAIN_SECOND,
		runtimev1.TimeGrain_TIME_GRAIN_MINUTE,
		runtimev1.TimeGrain_TIME_GRAIN_HOUR:
		return fmt.Sprintf(
			"SELECT ts AS %s FROM GENERATE_SERIES(CAST('%s' AS TIMESTAMP), CAST('%s' AS TIMESTAMP), INTERVAL '%s') AS bins(ts) WHERE ts < CAST('%s' AS TIMESTAMP)",
			d.EscapeAlias(alias), startStr, endStr, interval, endStr,
		), nil, nil
	default:
		tzStr := tz.String()
		utcExpr := fmt.Sprintf("(ts AT TIME ZONE '%s') AT TIME ZONE 'UTC'", tzStr)
		return fmt.Sprintf(
			"SELECT %[1]s AS %[2]s FROM GENERATE_SERIES(CAST('%[3]s' AS TIMESTAMPTZ) AT TIME ZONE '%[4]s', CAST('%[5]s' AS TIMESTAMPTZ) AT TIME ZONE '%[4]s', INTERVAL '%[6]s') AS bins(ts) WHERE %[1]s < CAST('%[5]s' AS TIMESTAMP)",
			utcExpr, d.EscapeAlias(alias), startStr, tzStr, endStr, interval,
		), nil, nil
	}
}

func (d *dialect) SelectInlineResults(result *drivers.Result) (string, []any, []any, error) {
	castTypes := make([]string, len(result.Schema.Fields))
	for i, field := range result.Schema.Fields {
		castType, err := d.CastToDataType(field.Type.Code)
		if err != nil {
			return "", nil, nil, fmt.Errorf("select inline: %w: %w", err, drivers.ErrOptimizationFailure)
		}
		castTypes[i] = castType
	}

	values := make([]any, len(result.Schema.Fields))
	valuePtrs := make([]any, len(result.Schema.Fields))
	for i := range values {
		valuePtrs[i] = &values[i]
	}

	var sql strings.Builder
	sql.WriteString("SELECT * FROM (VALUES ")
	var args, dimVals []any
	rows := 0
	for result.Next() {
		if err := result.Scan(valuePtrs...); err != nil {
			return "", nil, nil, fmt.Errorf("select inline: failed to scan value: %w", err)
		}
		if rows > 0 {
			sql.WriteString(", ")
		}
		sql.WriteString("(")
		dimVals = append(dimVals, values[0])
		for i, value := range values {
			if i > 0 {
				sql.WriteString(", ")
			}
			if value == nil {
				fmt.Fprintf(&sql, "CAST(NULL AS %s)", castTypes[i])
				continue
			}
			fmt.Fprintf(&sql, "CAST(? AS %s)", castTypes[i])
			if result.Schema.Fields[i].Type.Code == runtimev1.Type_CODE_DATE {
				t, ok := value.(time.Time)
				if !ok {
					return "", nil, nil, fmt.Errorf("select inline: could not cast value %v to time.Time for date type", value)
				}
				value = t.Format(time.DateOnly)
			}
			args = append(args, value)
		}
		sql.WriteString(")")
		rows++
	}
	if err := result.Err(); err != nil {
		return "", nil, nil, err
	}

	sql.WriteString(") AS t(")
	for i, field := range result.Schema.Fields {
		if i > 0 {
			sql.WriteString(", ")
		}
		sql.WriteString(d.EscapeAlias(field.Name))
	}
	sql.WriteString(")")
	return sql.String(), args, dimVals, nil
}

func (d *dialect) CastToDataType(typ runtimev1.Type_Code) (string, error) {
	switch typ {
	case runtimev1.Type_CODE_STRING:
		return "TEXT", nil
	case runtimev1.Type_CODE_INT8, runtimev1.Type_CODE_INT16, runtimev1.Type_CODE_INT32, runtimev1.Type_CODE_INT64,
		runtimev1.Type_CODE_UINT8, runtimev1.Type_CODE_UINT16, runtimev1.Type_CODE_UINT32, runtimev1.Type_CODE_UINT64:
		return "BIGINT", nil
	case runtimev1.Type_CODE_FLOAT32, runtimev1.Type_CODE_FLOAT64:
		return "DOUBLE PRECISION", nil
	case runtimev1.Type_CODE_BOOL:
		return "BOOLEAN", nil
	case runtimev1.Type_CODE_TIME:
		return "TIME", nil
	case runtimev1.Type_CODE_DATE:
		return "DATE", nil
	case runtimev1.Type_CODE_TIMESTAMP:
		return "TIMESTAMP", nil
	default:
		return "", fmt.Errorf("unsupported cast type %q for %s dialect", typ.String(), d.String())
	}
}

func (d *dialect) intervalForGrain(grain runtimev1.TimeGrain) (string, error) {
	if grain == runtimev1.TimeGrain_TIME_GRAIN_QUARTER {
		return "3 MONTH", nil
	}
	specifier := d.ConvertToDateTruncSpecifier(grain)
	if specifier == "" {
		return "", fmt.Errorf("unsupported time grain %q", grain.String())
	}
	return "1 " + specifier, nil
}
