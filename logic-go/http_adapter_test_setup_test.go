package logic

import opencodehttp "trich/internal/opencodehttp"

// Root package tests exercise the live HTTP/SSE adapter through the same
// constructor hook the command installs; the service package itself does not
// import the adapter implementation.
func init() {
	SetHTTPAdapterConstructors(opencodehttp.NewNamed, opencodehttp.NewWithRawToken)
}
