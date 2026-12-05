package httpx

import (
	"fmt"
	"math"

	"connectrpc.com/connect"
)

// Int32 converts an internal value to a signed protobuf field without losing
// data. The field label is safe to report. The underlying value stays private.
func Int32(value int, field string) (int32, error) {
	if value < math.MinInt32 || value > math.MaxInt32 {
		return 0, connect.NewError(connect.CodeDataLoss, fmt.Errorf("%s is outside Planner's supported numeric range", field))
	}
	return int32(value), nil
}
