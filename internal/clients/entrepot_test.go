package clients

import (
	"reflect"
	"strings"
	"testing"

	"github.com/crossplane/upjet/v2/pkg/terraform"
)

func TestProviderConfiguration(t *testing.T) {
	for name, tc := range map[string]struct {
		creds string
		want  terraform.ProviderConfiguration
		err   string
	}{
		"minimal": {
			creds: `{"url": "https://entrepot.example.com", "token": "t0k"}`,
			want:  terraform.ProviderConfiguration{"url": "https://entrepot.example.com", "token": "t0k"},
		},
		"everything, typed": {
			creds: `{"url": "u", "token": "t", "ca_cert_pem": "PEM", "insecure_skip_verify": true, "timeout_seconds": 90}`,
			want: terraform.ProviderConfiguration{"url": "u", "token": "t", "ca_cert_pem": "PEM",
				"insecure_skip_verify": true, "timeout_seconds": int64(90)},
		},
		"booleans and numbers as strings": {
			creds: `{"url": "u", "token": "t", "insecure_skip_verify": "false", "timeout_seconds": "30"}`,
			want: terraform.ProviderConfiguration{"url": "u", "token": "t",
				"insecure_skip_verify": false, "timeout_seconds": int64(30)},
		},
		"empty strings are unset": {
			creds: `{"url": "u", "token": "t", "ca_cert_pem": ""}`,
			want:  terraform.ProviderConfiguration{"url": "u", "token": "t"},
		},
		"missing token":    {creds: `{"url": "u"}`, err: "token is required"},
		"missing url":      {creds: `{"token": "t"}`, err: "url is required"},
		"not JSON":         {creds: `url=u`, err: "cannot unmarshal"},
		"bad boolean":      {creds: `{"url": "u", "token": "t", "insecure_skip_verify": "maybe"}`, err: "true or false"},
		"bad timeout":      {creds: `{"url": "u", "token": "t", "timeout_seconds": "soon"}`, err: "number of seconds"},
		"token not string": {creds: `{"url": "u", "token": 42}`, err: "token must be a string"},
		"typo":             {creds: `{"url": "u", "token": "t", "tokne": "x"}`, err: `unknown key "tokne"`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := providerConfiguration([]byte(tc.creds))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
