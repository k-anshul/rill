package executor

import (
	"fmt"
	"strings"

	runtimev1 "github.com/rilldata/rill/proto/gen/rill/runtime/v1"
	"github.com/rilldata/rill/runtime/drivers"
	"github.com/rilldata/rill/runtime/metricsview"
)

// rewriteMySQLComparisons replaces comparison FULL OUTER JOINs with a unioned dimension spine and two LEFT JOINs.
// It also projects dimensions from the preserved side of optimized LEFT/RIGHT JOINs to avoid MySQL promoting DATE dimensions to DATETIME.
func (e *Executor) rewriteMySQLComparisons(a *metricsview.AST) {
	if e.olap.Dialect().String() != drivers.DialectNameMySQL {
		return
	}
	e.rewriteMySQLComparisonsWalk(a, a.Root)
}

func (e *Executor) rewriteMySQLComparisonsWalk(a *metricsview.AST, n *metricsview.SelectNode) {
	if n.FromSelect != nil {
		e.rewriteMySQLComparisonsWalk(a, n.FromSelect)
	}
	for _, join := range n.LeftJoinSelects {
		e.rewriteMySQLComparisonsWalk(a, join)
	}
	for _, join := range n.CrossJoinSelects {
		e.rewriteMySQLComparisonsWalk(a, join)
	}
	if n.SpineSelect != nil {
		e.rewriteMySQLComparisonsWalk(a, n.SpineSelect)
	}
	if n.JoinComparisonSelect == nil {
		return
	}
	e.rewriteMySQLComparisonsWalk(a, n.JoinComparisonSelect)
	if n.JoinComparisonType != metricsview.JoinTypeFull {
		var dimensionSource *metricsview.SelectNode
		switch n.JoinComparisonType {
		case metricsview.JoinTypeLeft:
			dimensionSource = n.FromSelect
		case metricsview.JoinTypeRight:
			dimensionSource = n.JoinComparisonSelect
		}
		if dimensionSource != nil {
			for i, dim := range n.DimFields {
				dim.Expr = mysqlComparisonDimensionExpr(a, dimensionSource.Alias, dim.Name)
				n.DimFields[i] = dim
			}
		}
		return
	}

	base := n.FromSelect
	comparison := n.JoinComparisonSelect
	a.ConvertToCTE(base)
	a.ConvertToCTE(comparison)

	var sb strings.Builder
	if len(base.DimFields) == 0 {
		sb.WriteString("SELECT 1")
	} else {
		writeDimensions := func(source *metricsview.SelectNode) {
			sb.WriteString("SELECT ")
			for i, dim := range source.DimFields {
				if i > 0 {
					sb.WriteString(", ")
				}
				fmt.Fprintf(&sb, "%s AS %s", a.Dialect.EscapeMemberAlias(source.Alias, dim.Name), a.Dialect.EscapeAlias(dim.Name))
			}
			fmt.Fprintf(&sb, " FROM %s", a.Dialect.EscapeIdentifier(source.Alias))
		}
		writeDimensions(base)
		sb.WriteString(" UNION ")
		writeDimensions(comparison)
	}

	spine := &metricsview.SelectNode{
		RawSelect: &metricsview.ExprNode{Expr: sb.String()},
		Alias:     a.GenerateIdentifier(),
		DimFields: base.DimFields,
	}
	for i, dim := range n.DimFields {
		dim.Expr = mysqlComparisonDimensionExpr(a, spine.Alias, dim.Name)
		n.DimFields[i] = dim
	}
	n.FromSelect = spine
	n.LeftJoinSelects = append(n.LeftJoinSelects, base, comparison)
	n.JoinComparisonSelect = nil
	n.JoinComparisonType = metricsview.JoinTypeUnspecified
}

func mysqlComparisonDimensionExpr(a *metricsview.AST, tableAlias, name string) string {
	expr := a.Dialect.EscapeMemberAlias(tableAlias, name)
	for _, dim := range a.MetricsView.Dimensions {
		if dim.Name == name && dim.DataType != nil && dim.DataType.Code == runtimev1.Type_CODE_DATE {
			return fmt.Sprintf("DATE_FORMAT(%s, '%%Y-%%m-%%d')", expr)
		}
	}
	return expr
}

// rewriteMySQLOrderBy wraps ordered SELECTs so null-placement expressions resolve against projected aliases.
// Without the wrapper, MySQL resolves aliases inside expressions against underlying columns, which can be ambiguous or incompatible with GROUP BY.
func (e *Executor) rewriteMySQLOrderBy(a *metricsview.AST) {
	if e.olap.Dialect().String() != drivers.DialectNameMySQL {
		return
	}
	e.rewriteMySQLOrderByWalk(a, a.Root)
}

func (e *Executor) rewriteMySQLOrderByWalk(a *metricsview.AST, n *metricsview.SelectNode) {
	if n.FromSelect != nil {
		e.rewriteMySQLOrderByWalk(a, n.FromSelect)
	}
	for _, join := range n.LeftJoinSelects {
		e.rewriteMySQLOrderByWalk(a, join)
	}
	for _, join := range n.CrossJoinSelects {
		e.rewriteMySQLOrderByWalk(a, join)
	}
	if n.SpineSelect != nil {
		e.rewriteMySQLOrderByWalk(a, n.SpineSelect)
	}
	if n.JoinComparisonSelect != nil {
		e.rewriteMySQLOrderByWalk(a, n.JoinComparisonSelect)
	}
	if len(n.OrderBy) == 0 || n.RawSelect != nil {
		return
	}

	orderBy := n.OrderBy
	limit := n.Limit
	offset := n.Offset
	n.OrderBy = nil
	n.Limit = nil
	n.Offset = nil
	a.WrapSelect(n, a.GenerateIdentifier())
	n.OrderBy = orderBy
	n.Limit = limit
	n.Offset = offset
}
