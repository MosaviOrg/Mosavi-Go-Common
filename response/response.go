package response

import (
	"errors"
	"net/http"

	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
	"github.com/gin-gonic/gin"
)

// Result is the unified response structure, compatible with each module's res.Result[T]
// The HTTP status code is always 200; the business status is carried in the Code field
type Result struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data interface{} `json:"data"`
	// Notice is a notice the client should display (Toast / Dialog); the field is omitted when nil
	Notice *appnotice.Notice `json:"notice,omitempty"`
}

// Success returns a success response
// data: the business data, placed in the data field
func Success(ctx *gin.Context, data interface{}) {
	ctx.JSON(http.StatusOK, Result{
		Code: 0,
		Msg:  "success",
		Data: data,
	})
}

// SuccessWithNotice returns a success response with a notice
func SuccessWithNotice(ctx *gin.Context, data interface{}, notice *appnotice.Notice) {
	ctx.JSON(http.StatusOK, Result{
		Code:   0,
		Msg:    "success",
		Data:   data,
		Notice: notice,
	})
}

// Error returns an error response
// It recognizes *xerror.Error automatically and extracts the business error code and msg
// Anything other than *xerror.Error returns 6409 + a fallback msg, without exposing internal error details
func Error(ctx *gin.Context, err error) {
	ctx.JSON(http.StatusOK, errorResult(err))
}

// ErrorWithNotice returns an error response with a notice; code / msg follow the same rules as Error
func ErrorWithNotice(ctx *gin.Context, err error, notice *appnotice.Notice) {
	r := errorResult(err)
	r.Notice = notice
	ctx.JSON(http.StatusOK, r)
}

func errorResult(err error) Result {
	var xe *xerror.Error
	if errors.As(err, &xe) {
		return Result{Code: xe.Code, Msg: xe.Msg}
	}
	return Result{Code: xerror.CodeDecryptRequestFailed, Msg: "request processing failed"}
}

// ErrorWithCode returns an error response with a custom error code
// It lets each module use its own business error code scheme
func ErrorWithCode(ctx *gin.Context, code int, msg string) {
	ctx.JSON(http.StatusOK, Result{
		Code: code,
		Msg:  msg,
		Data: nil,
	})
}
