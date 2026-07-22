package mysql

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

var DialectMySQL drivers.Dialect = func() drivers.Dialect {
	d := &dialect{}
	d.BaseDialect = drivers.NewBaseDialect(drivers.DialectNameMySQL, EscapeIdentifier, EscapeIdentifier)
	return d
}()

func (d *dialect) SupportsILike() bool {
	return false
}

func (d *dialect) SafeDivideExpression(numExpr, denExpr string) string {
	return fmt.Sprintf("(%s)/(%s)", numExpr, denExpr)
}

func (d *dialect) OrderByExpression(name string, desc bool) string {
	escaped := d.EscapeIdentifier(name)
	res := fmt.Sprintf("%s IS NULL, %s", escaped, escaped)
	if desc {
		res += " DESC"
	}
	return res
}

func (d *dialect) OrderByAliasExpression(name string, desc bool) string {
	escaped := d.EscapeAlias(name)
	res := fmt.Sprintf("%s IS NULL, %s", escaped, escaped)
	if desc {
		res += " DESC"
	}
	return res
}

func (d *dialect) JoinOnExpression(lhs, rhs string) string {
	return fmt.Sprintf("%s <=> %s", lhs, rhs)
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
	if tz != "" {
		expr = fmt.Sprintf("CONVERT_TZ(%s, 'UTC', '%s')", expr, tz)
	}

	var shiftUnit string
	var shiftAmount int
	if grain == runtimev1.TimeGrain_TIME_GRAIN_WEEK && firstDayOfWeek > 1 {
		shiftUnit = "DAY"
		shiftAmount = 8 - firstDayOfWeek
	} else if grain == runtimev1.TimeGrain_TIME_GRAIN_YEAR && firstMonthOfYear > 1 {
		shiftUnit = "MONTH"
		shiftAmount = 13 - firstMonthOfYear
	}
	if shiftUnit != "" {
		expr = fmt.Sprintf("TIMESTAMPADD(%s, %d, %s)", shiftUnit, shiftAmount, expr)
	}

	var result string
	switch grain {
	case runtimev1.TimeGrain_TIME_GRAIN_MILLISECOND:
		result = fmt.Sprintf("TIMESTAMPADD(MICROSECOND, -(MICROSECOND(%[1]s) %% 1000), %[1]s)", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_SECOND:
		result = fmt.Sprintf("TIMESTAMPADD(MICROSECOND, -MICROSECOND(%[1]s), %[1]s)", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_MINUTE:
		result = fmt.Sprintf("TIMESTAMP(DATE(%[1]s), MAKETIME(HOUR(%[1]s), MINUTE(%[1]s), 0))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_HOUR:
		result = fmt.Sprintf("TIMESTAMP(DATE(%[1]s), MAKETIME(HOUR(%[1]s), 0, 0))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_DAY:
		result = fmt.Sprintf("TIMESTAMP(DATE(%s))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_WEEK:
		result = fmt.Sprintf("TIMESTAMP(DATE_SUB(DATE(%[1]s), INTERVAL WEEKDAY(%[1]s) DAY))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_MONTH:
		result = fmt.Sprintf("TIMESTAMP(DATE_FORMAT(%s, '%%Y-%%m-01'))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_QUARTER:
		result = fmt.Sprintf("TIMESTAMPADD(MONTH, (QUARTER(%[1]s) - 1) * 3, MAKEDATE(YEAR(%[1]s), 1))", expr)
	case runtimev1.TimeGrain_TIME_GRAIN_YEAR:
		result = fmt.Sprintf("TIMESTAMP(MAKEDATE(YEAR(%s), 1))", expr)
	default:
		return "", fmt.Errorf("unsupported time grain %q for MySQL dialect", grain.String())
	}

	if shiftUnit != "" {
		result = fmt.Sprintf("TIMESTAMPADD(%s, -%d, %s)", shiftUnit, shiftAmount, result)
	}
	if tz != "" {
		result = fmt.Sprintf("CONVERT_TZ(%s, '%s', 'UTC')", result, tz)
	}
	return result, nil
}

func (d *dialect) DateDiff(grain runtimev1.TimeGrain, t1, t2 time.Time) (string, error) {
	t1Str := t1.UTC().Format("2006-01-02 15:04:05.999999")
	t2Str := t2.UTC().Format("2006-01-02 15:04:05.999999")
	if grain == runtimev1.TimeGrain_TIME_GRAIN_MILLISECOND {
		return fmt.Sprintf("TIMESTAMPDIFF(MICROSECOND, CAST('%s' AS DATETIME(6)), CAST('%s' AS DATETIME(6))) / 1000", t1Str, t2Str), nil
	}
	return fmt.Sprintf("TIMESTAMPDIFF(%s, CAST('%s' AS DATETIME(6)), CAST('%s' AS DATETIME(6)))", d.ConvertToDateTruncSpecifier(grain), t1Str, t2Str), nil
}

func (d *dialect) IntervalSubtract(tsExpr, unitExpr string, grain runtimev1.TimeGrain) (string, error) {
	if grain == runtimev1.TimeGrain_TIME_GRAIN_MILLISECOND {
		return fmt.Sprintf("TIMESTAMPADD(MICROSECOND, -((%s) * 1000), %s)", unitExpr, tsExpr), nil
	}
	return fmt.Sprintf("TIMESTAMPADD(%s, -(%s), %s)", d.ConvertToDateTruncSpecifier(grain), unitExpr, tsExpr), nil
}

func (d *dialect) SelectTimeRangeBins(start, end time.Time, grain runtimev1.TimeGrain, alias string, tz *time.Location, firstDay, firstMonth int) (string, []any, error) {
	g := timeutil.TimeGrainFromAPI(grain)
	start = timeutil.TruncateTime(start, g, tz, firstDay, firstMonth)

	var sb strings.Builder
	for t := start; t.Before(end); t = timeutil.OffsetTime(t, g, 1, tz) {
		if sb.Len() > 0 {
			sb.WriteString(" UNION ALL ")
		}
		fmt.Fprintf(&sb, "SELECT CAST('%s' AS DATETIME(6)) AS %s", t.UTC().Format("2006-01-02 15:04:05.999999"), d.EscapeAlias(alias))
	}
	return sb.String(), nil, nil
}

func (d *dialect) SelectInlineResults(result *drivers.Result) (string, []any, []any, error) {
	for _, field := range result.Schema.Fields {
		if field.Type.Code == runtimev1.Type_CODE_DATE {
			return "", nil, nil, fmt.Errorf("select inline: date fields are not supported for MySQL: %w", drivers.ErrOptimizationFailure)
		}
	}
	return d.BaseDialect.SelectInlineResults(result)
}

func EscapeIdentifier(ident string) string {
	if ident == "" {
		return ident
	}
	// MySQL uses backticks for quoting identifiers
	// Replace any backticks inside the identifier with double backticks.
	return fmt.Sprintf("`%s`", strings.ReplaceAll(ident, "`", "``"))
}
