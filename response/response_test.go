package response

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MosaviOrg/Mosavi-Go-Common/appnotice"
	"github.com/MosaviOrg/Mosavi-Go-Common/xerror"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// newTestContext creates a gin.Context for tests
func newTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	return ctx, w
}

// parseResult parses the Result from the recorder (HTTP 200 case)
func parseResult(t *testing.T, w *httptest.ResponseRecorder) Result {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Errorf("want HTTP 200, got=%d", w.Code)
	}
	var r Result
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	return r
}

func TestSuccess(t *testing.T) {
	ctx, w := newTestContext()
	Success(ctx, map[string]string{"id": "123"})

	r := parseResult(t, w)
	if r.Code != 0 {
		t.Errorf("want code=0, got=%d", r.Code)
	}
	if r.Msg != "success" {
		t.Errorf("want msg=success, got=%s", r.Msg)
	}
	if r.Data == nil {
		t.Error("want data to be non-nil")
	}
}

func TestSuccess_NilData(t *testing.T) {
	ctx, w := newTestContext()
	Success(ctx, nil)

	r := parseResult(t, w)
	if r.Code != 0 {
		t.Errorf("want code=0, got=%d", r.Code)
	}
	if r.Data != nil {
		t.Errorf("want data=nil, got=%v", r.Data)
	}
}

func TestError_XerrorError(t *testing.T) {
	ctx, w := newTestContext()
	err := xerror.NewDecryptRequestFailed(fmt.Errorf("bad key"))
	Error(ctx, err)

	r := parseResult(t, w)
	if r.Code != xerror.CodeDecryptRequestFailed {
		t.Errorf("want code=%d, got=%d", xerror.CodeDecryptRequestFailed, r.Code)
	}
	if r.Msg != "request body decryption failed" {
		t.Errorf("want msg=request body decryption failed, got=%s", r.Msg)
	}
}

func TestError_GenericError(t *testing.T) {
	ctx, w := newTestContext()
	Error(ctx, fmt.Errorf("something went wrong"))

	r := parseResult(t, w)
	if r.Code != xerror.CodeDecryptRequestFailed {
		t.Errorf("want code=%d, got=%d", xerror.CodeDecryptRequestFailed, r.Code)
	}
	if r.Msg != "request processing failed" {
		t.Errorf("want msg=request processing failed, got=%s", r.Msg)
	}
}

func TestErrorWithCode(t *testing.T) {
	ctx, w := newTestContext()
	ErrorWithCode(ctx, 4001, "Token does not exist")

	r := parseResult(t, w)
	if r.Code != 4001 {
		t.Errorf("want code=4001, got=%d", r.Code)
	}
	if r.Msg != "Token does not exist" {
		t.Errorf("want msg=Token does not exist, got=%s", r.Msg)
	}
	if r.Data != nil {
		t.Errorf("want data=nil, got=%v", r.Data)
	}
}

func TestError_WrappedXerror(t *testing.T) {
	ctx, w := newTestContext()
	// Simulate the case where the error is wrapped once more by fmt.Errorf
	inner := xerror.New(6409, "request body decryption failed")
	err := fmt.Errorf("middleware: %w", inner)
	Error(ctx, err)

	r := parseResult(t, w)
	if r.Code != 6409 {
		t.Errorf("want code=6409, got=%d", r.Code)
	}
}

func TestNotice(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*gin.Context)
		want string
	}{
		{"no notice output when there is none", func(c *gin.Context) { Success(c, nil) },
			`{"code":0,"msg":"success","data":null}`},
		{"success with Toast", func(c *gin.Context) { SuccessWithNotice(c, map[string]int{}, appnotice.Toast("Request submitted")) },
			`{"code":0,"msg":"success","data":{},"notice":{"type":"toast","title":"","content":"Request submitted"}}`},
		{"success with nil notice", func(c *gin.Context) { SuccessWithNotice(c, nil, nil) },
			`{"code":0,"msg":"success","data":null}`},
		{"failure with Dialog", func(c *gin.Context) {
			ErrorWithNotice(c, xerror.New(8608, "group full"), appnotice.Dialog("Unable to join", "The call is full"))
		}, `{"code":8608,"msg":"group full","data":null,"notice":{"type":"dialog","title":"Unable to join","content":"The call is full"}}`},
		{"failure with non-xerror fallback", func(c *gin.Context) { ErrorWithNotice(c, fmt.Errorf("boom"), appnotice.Toast("Try again later")) },
			`{"code":6409,"msg":"request processing failed","data":null,"notice":{"type":"toast","title":"","content":"Try again later"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, w := newTestContext()
			tc.call(ctx)
			if w.Code != http.StatusOK || w.Body.String() != tc.want {
				t.Fatalf("got %d %s; want 200 %s", w.Code, w.Body.String(), tc.want)
			}
		})
	}
}
