package main

import (
	"context"
	"testing"
	"time"

	"github.com/crossplane-contrib/function-tag-manager/filters"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/durationpb"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
)

func TestRunFunction(t *testing.T) {
	type args struct {
		ctx context.Context
		req *fnv1.RunFunctionRequest
	}

	type want struct {
		rsp *fnv1.RunFunctionResponse
		err error
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"BadInput": {
			reason: "The Function should return an error when given incorrect input",
			args: args{
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"addTagsX": [
						  {
							"type": "FromValue",
							"policy": "Replace",
							"tags": {
							  "from": "value",
							  "add": "tags"
							}
						  },
						  {
							"type": "FromCompositeFieldPath",
							"fromFieldPath": "spec.parameters.additionalTags",
							"policy": "Replace"
						  },
						  {
							"type": "FromCompositeFieldPath",
							"fromFieldPath": "spec.parameters.optionalTags",
							"policy": "Retain"
						  }
						],
						"ignoreTagsY": [
						  {
							"type": "FromValue",
							"policy": "Replace",
							"keys": [
							  "external-tag-1",
							  "external-tag-2"
							]
						  }
						]
					  }`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Meta: &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(response.DefaultTTL)},
					Results: []*fnv1.Result{
						{
							Severity: fnv1.Severity_SEVERITY_FATAL,
							Message:  "cannot get Function input from *v1.RunFunctionRequest: cannot get function input *v1beta1.ManagedTags from *v1.RunFunctionRequest...",
							Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
						},
					},
				},
			},
		},
		"ResponseIsReturned": {
			reason: "The Function should return an empty result with no desired resources",
			args: args{
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"addTags": [
						  {
							"type": "FromValue",
							"policy": "Replace",
							"tags": {
							  "from": "value",
							  "add": "tags"
							}
						  },
						  {
							"type": "FromCompositeFieldPath",
							"fromFieldPath": "spec.parameters.additionalTags",
							"policy": "Replace"
						  },
						  {
							"type": "FromCompositeFieldPath",
							"fromFieldPath": "spec.parameters.optionalTags",
							"policy": "Retain"
						  }
						],
						"ignoreTags": [
						  {
							"type": "FromValue",
							"policy": "Replace",
							"keys": [
							  "external-tag-1",
							  "external-tag-2"
							]
						  }
						]
					  }`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Desired: &fnv1.State{},
					Meta:    &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(response.DefaultTTL)},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := NewFunction(logging.NewNopLogger(), response.DefaultTTL)
			if err != nil {
				t.Fatalf("NewFunction(...): %v", err)
			}

			rsp, err := f.RunFunction(tc.args.ctx, tc.args.req)

			if diff := cmp.Diff(tc.want.rsp, rsp,
				protocmp.IgnoreFields(&fnv1.Result{}, "message"), // ignore error messages on parsing input
				protocmp.Transform()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want rsp, +got rsp:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestRunFunctionCacheTTL(t *testing.T) {
	type args struct {
		ctx context.Context
		ttl time.Duration
		req *fnv1.RunFunctionRequest
	}

	type want struct {
		rsp *fnv1.RunFunctionResponse
		err error
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"CustomTTL": {
			reason: "The TTL in the input should override the Function's TTL",
			args: args{
				ttl: 30 * time.Second,
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manager.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"ttl": "5m"
					}`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Desired: &fnv1.State{},
					Meta:    &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(5 * time.Minute)},
				},
			},
		},
		"ZeroTTL": {
			reason: "The Function should accept a TTL of zero",
			args: args{
				ttl: response.DefaultTTL,
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manager.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"ttl": "0s"
					}`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Desired: &fnv1.State{},
					Meta:    &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(0)},
				},
			},
		},
		"FunctionTTL": {
			reason: "The Function should use its own TTL when the input doesn't set one",
			args: args{
				ttl: 30 * time.Second,
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manager.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags"
					}`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Desired: &fnv1.State{},
					Meta:    &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(30 * time.Second)},
				},
			},
		},
		"InvalidTTL": {
			reason: "The Function should return a fatal result when the TTL can't be parsed",
			args: args{
				ttl: response.DefaultTTL,
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manager.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"ttl": "5"
					}`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Meta: &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(response.DefaultTTL)},
					Results: []*fnv1.Result{
						{
							Severity: fnv1.Severity_SEVERITY_FATAL,
							Message:  `cannot parse ttl: time: missing unit in duration "5"`,
							Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
						},
					},
				},
			},
		},
		"NegativeTTL": {
			reason: "The Function should return a fatal result when the TTL is negative",
			args: args{
				ttl: response.DefaultTTL,
				req: &fnv1.RunFunctionRequest{
					Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
					Input: resource.MustStructJSON(`{
						"apiVersion": "tag-manager.fn.crossplane.io/v1beta1",
						"kind": "ManagedTags",
						"ttl": "-1s"
					}`),
				},
			},
			want: want{
				rsp: &fnv1.RunFunctionResponse{
					Meta: &fnv1.ResponseMeta{Tag: "tag-manager", Ttl: durationpb.New(response.DefaultTTL)},
					Results: []*fnv1.Result{
						{
							Severity: fnv1.Severity_SEVERITY_FATAL,
							Message:  "ttl duration cannot be negative",
							Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
						},
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := NewFunction(logging.NewNopLogger(), tc.args.ttl)
			if err != nil {
				t.Fatalf("NewFunction(...): %v", err)
			}

			rsp, err := f.RunFunction(tc.args.ctx, tc.args.req)

			if diff := cmp.Diff(tc.want.rsp, rsp, protocmp.Transform()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want rsp, +got rsp:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestRunFunctionFields(t *testing.T) {
	// A filter for providers that don't call their tags field `tags`. The GCP
	// resource also reports the tags that exist on the external resource,
	// including those set outside Crossplane, in a different field.
	f := &Function{
		log: logging.NewNopLogger(),
		ttl: response.DefaultTTL,
		filter: filters.ResourceFilter{
			"storage.gcp.upbound.io/Bucket": {Spec: "labels", Observed: "effectiveLabels"},
			"ec2.aws.upbound.io/VPC":        {Spec: "tags", Observed: "tags"},
		},
	}

	req := &fnv1.RunFunctionRequest{
		Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
		Input: resource.MustStructJSON(`{
			"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
			"kind": "ManagedTags",
			"addTags": [{"type": "FromValue", "policy": "Replace", "tags": {"added": "tag"}}],
			"ignoreTags": [{"type": "FromValue", "policy": "Replace", "keys": ["external"]}],
			"removeTags": [{"type": "FromValue", "keys": ["remove"]}]
		}`),
		Observed: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				"bucket": {Resource: resource.MustStructJSON(`{
					"apiVersion": "storage.gcp.upbound.io/v1beta1",
					"kind": "Bucket",
					"status": {"atProvider": {
						"labels": {"external": "notReported"},
						"effectiveLabels": {"external": "fromObserved"}
					}}
				}`)},
				"vpc": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"status": {"atProvider": {"tags": {"external": "fromObserved"}}}
				}`)},
			},
		},
		Desired: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				"bucket": {Resource: resource.MustStructJSON(`{
					"apiVersion": "storage.gcp.upbound.io/v1beta1",
					"kind": "Bucket",
					"spec": {"forProvider": {"labels": {"existing": "label", "remove": "me"}}}
				}`)},
				"vpc": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"spec": {"forProvider": {"tags": {"existing": "tag", "remove": "me"}}}
				}`)},
				"unsupported": {Resource: resource.MustStructJSON(`{
					"apiVersion": "example.crossplane.io/v1",
					"kind": "Other",
					"spec": {"forProvider": {"region": "us-east-1"}}
				}`)},
			},
		},
	}

	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
	}

	want := map[string]map[string]any{
		"bucket": {
			"apiVersion": "storage.gcp.upbound.io/v1beta1",
			"kind":       "Bucket",
			"spec": map[string]any{"forProvider": map[string]any{
				"labels": map[string]any{"existing": "label", "added": "tag", "external": "fromObserved"},
			}},
		},
		"vpc": {
			"apiVersion": "ec2.aws.upbound.io/v1beta1",
			"kind":       "VPC",
			"spec": map[string]any{"forProvider": map[string]any{
				"tags": map[string]any{"existing": "tag", "added": "tag", "external": "fromObserved"},
			}},
		},
		"unsupported": {
			"apiVersion": "example.crossplane.io/v1",
			"kind":       "Other",
			"spec":       map[string]any{"forProvider": map[string]any{"region": "us-east-1"}},
		},
	}

	got := make(map[string]map[string]any)
	for name, r := range rsp.GetDesired().GetResources() {
		got[name] = r.GetResource().AsMap()
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("f.RunFunction(...): -want desired, +got desired:\n%s", diff)
	}

	// Tagging succeeded, so the Function shouldn't emit any results. Results
	// become events on the XR, and an event on every reconcile is noise.
	if diff := cmp.Diff([]*fnv1.Result(nil), rsp.GetResults(), protocmp.Transform()); diff != "" {
		t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
	}
}

func TestRunFunctionTagError(t *testing.T) {
	log := &recordingLogger{}
	f := &Function{
		log:    log,
		ttl:    response.DefaultTTL,
		filter: filters.ResourceFilter{"ec2.aws.upbound.io/VPC": {Spec: "tags", Observed: "tags"}},
	}

	req := &fnv1.RunFunctionRequest{
		Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
		Input: resource.MustStructJSON(`{
			"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
			"kind": "ManagedTags",
			"addTags": [{"type": "FromValue", "policy": "Replace", "tags": {"added": "tag"}}]
		}`),
		Observed: &fnv1.State{
			Composite: &fnv1.Resource{Resource: resource.MustStructJSON(`{
				"apiVersion": "example.crossplane.io/v1",
				"kind": "XNetwork",
				"metadata": {"name": "my-network"}
			}`)},
		},
		Desired: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				// spec.forProvider isn't an object, so tags can't be added.
				"broken": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"spec": {"forProvider": "invalid"}
				}`)},
				"vpc": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"spec": {"forProvider": {"tags": {"existing": "tag"}}}
				}`)},
			},
		},
	}

	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
	}

	// A resource that can't be tagged should produce a warning, so the failure
	// is visible without debug logging.
	wantResults := []*fnv1.Result{{
		Severity: fnv1.Severity_SEVERITY_WARNING,
		Message:  `cannot add tags to composed resource "broken": cannot get tags from spec.forProvider.tags: spec.forProvider: not an object`,
		Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
	}}
	if diff := cmp.Diff(wantResults, rsp.GetResults(), protocmp.Transform()); diff != "" {
		t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
	}

	// Other resources should still be tagged.
	wantTags := map[string]any{"existing": "tag", "added": "tag"}

	gotTags := rsp.GetDesired().GetResources()["vpc"].GetResource().AsMap()["spec"].(map[string]any)["forProvider"].(map[string]any)["tags"]
	if diff := cmp.Diff(wantTags, gotTags); diff != "" {
		t.Errorf("f.RunFunction(...): -want vpc tags, +got vpc tags:\n%s", diff)
	}

	// Logs about the failure should identify the XR.
	wantXR := map[string]any{
		"xr-apiversion": "example.crossplane.io/v1",
		"xr-kind":       "XNetwork",
		"xr-name":       "my-network",
	}

	entry, ok := log.find("error updating tags")
	if !ok {
		t.Fatalf("f.RunFunction(...): no %q log entry in %v", "error updating tags", *log.entries)
	}

	for k, want := range wantXR {
		if got := entry[k]; got != want {
			t.Errorf("f.RunFunction(...): log key %q: want %q, got %q", k, want, got)
		}
	}
}

func TestRunFunctionRemoveTagError(t *testing.T) {
	f := &Function{
		log:    logging.NewNopLogger(),
		ttl:    response.DefaultTTL,
		filter: filters.ResourceFilter{"ec2.aws.upbound.io/VPC": {Spec: "tags", Observed: "tags"}},
	}

	// Only removeTags is set, so there are no tags to add.
	req := &fnv1.RunFunctionRequest{
		Meta: &fnv1.RequestMeta{Tag: "tag-manager"},
		Input: resource.MustStructJSON(`{
			"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
			"kind": "ManagedTags",
			"removeTags": [{"type": "FromValue", "keys": ["remove"]}]
		}`),
		Observed: &fnv1.State{
			Composite: &fnv1.Resource{Resource: resource.MustStructJSON(`{
				"apiVersion": "example.crossplane.io/v1",
				"kind": "XNetwork",
				"metadata": {"name": "my-network"}
			}`)},
		},
		Desired: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				// spec.forProvider isn't an object, so tags can't be removed.
				"broken": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"spec": {"forProvider": "invalid"}
				}`)},
			},
		},
	}

	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
	}

	// The only warning should be about removing tags. No tags were requested,
	// so there should be no warning about adding them.
	wantResults := []*fnv1.Result{{
		Severity: fnv1.Severity_SEVERITY_WARNING,
		Message:  `cannot remove tags from composed resource "broken": cannot get tags from spec.forProvider.tags: spec.forProvider: not an object`,
		Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
	}}
	if diff := cmp.Diff(wantResults, rsp.GetResults(), protocmp.Transform()); diff != "" {
		t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
	}
}

func TestRunFunctionInvalidInput(t *testing.T) {
	cases := map[string]struct {
		input string
		want  string
	}{
		"AddTagsMissingFromFieldPath": {
			input: `"addTags": [{"type": "FromCompositeFieldPath", "policy": "Replace"}]`,
			want:  "invalid Function input: addTags[0]: fromFieldPath is required when type is FromCompositeFieldPath",
		},
		"IgnoreTagsEmptyFromFieldPath": {
			input: `"ignoreTags": [{"type": "FromValue", "keys": ["a"]}, {"type": "FromEnvironmentFieldPath", "fromFieldPath": ""}]`,
			want:  "invalid Function input: ignoreTags[1]: fromFieldPath is required when type is FromEnvironmentFieldPath",
		},
		"RemoveTagsMissingFromFieldPath": {
			input: `"removeTags": [{"type": "FromCompositeFieldPath"}]`,
			want:  "invalid Function input: removeTags[0]: fromFieldPath is required when type is FromCompositeFieldPath",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &Function{log: logging.NewNopLogger(), ttl: response.DefaultTTL, filter: filters.ResourceFilter{}}

			req := &fnv1.RunFunctionRequest{
				Input: resource.MustStructJSON(`{
					"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
					"kind": "ManagedTags",
					` + tc.input + `
				}`),
				Observed: &fnv1.State{
					Composite: &fnv1.Resource{Resource: resource.MustStructJSON(`{
						"apiVersion": "example.crossplane.io/v1",
						"kind": "XNetwork",
						"metadata": {"name": "my-network"}
					}`)},
				},
			}

			rsp, err := f.RunFunction(context.Background(), req)
			if err != nil {
				t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
			}

			want := []*fnv1.Result{{
				Severity: fnv1.Severity_SEVERITY_FATAL,
				Message:  tc.want,
				Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
			}}
			if diff := cmp.Diff(want, rsp.GetResults(), protocmp.Transform()); diff != "" {
				t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
			}
		})
	}
}

func TestRunFunctionFieldPathWarnings(t *testing.T) {
	f := &Function{
		log:    logging.NewNopLogger(),
		ttl:    response.DefaultTTL,
		filter: filters.ResourceFilter{"ec2.aws.upbound.io/VPC": {Spec: "tags", Observed: "tags"}},
	}

	vpc := `{
		"apiVersion": "ec2.aws.upbound.io/v1beta1",
		"kind": "VPC",
		"spec": {"forProvider": {"tags": {"existing": "tag"}}},
		"status": {"atProvider": {"tags": {"existing": "tag"}}}
	}`

	req := &fnv1.RunFunctionRequest{
		Input: resource.MustStructJSON(`{
			"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
			"kind": "ManagedTags",
			"addTags": [
				{"type": "FromCompositeFieldPath", "fromFieldPath": "spec.tags"},
				{"type": "FromCompositeFieldPath", "fromFieldPath": "spec.optional"},
				{"type": "FromValue", "tags": {"added": "tag"}}
			],
			"ignoreTags": [{"type": "FromCompositeFieldPath", "fromFieldPath": "spec.ignore"}]
		}`),
		Observed: &fnv1.State{
			// spec.tags and spec.ignore have the wrong types. spec.optional
			// doesn't exist, which isn't an error.
			Composite: &fnv1.Resource{Resource: resource.MustStructJSON(`{
				"apiVersion": "example.crossplane.io/v1",
				"kind": "XNetwork",
				"metadata": {"name": "my-network"},
				"spec": {"tags": "not-a-map", "ignore": "not-a-list"}
			}`)},
			Resources: map[string]*fnv1.Resource{
				"vpc-a": {Resource: resource.MustStructJSON(vpc)},
				"vpc-b": {Resource: resource.MustStructJSON(vpc)},
			},
		},
		Desired: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				"vpc-a": {Resource: resource.MustStructJSON(vpc)},
				"vpc-b": {Resource: resource.MustStructJSON(vpc)},
			},
		},
	}

	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
	}

	// Each misconfigured field path should produce one warning. The ignoreTags
	// lookup runs for both resources, but should only warn once.
	want := []*fnv1.Result{
		{
			Severity: fnv1.Severity_SEVERITY_WARNING,
			Message:  `cannot resolve addTags[0]: cannot read composite resource field "spec.tags": cannot unmarshal value from JSON: json: cannot unmarshal string into Go value of type v1beta1.Tags`,
			Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
		},
		{
			Severity: fnv1.Severity_SEVERITY_WARNING,
			Message:  `cannot resolve ignoreTags[0]: cannot read composite resource field "spec.ignore": cannot unmarshal value from JSON: json: cannot unmarshal string into Go value of type []string`,
			Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
		},
	}
	if diff := cmp.Diff(want, rsp.GetResults(), protocmp.Transform()); diff != "" {
		t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
	}

	// The entries that could be read should still be applied.
	for _, name := range []string{"vpc-a", "vpc-b"} {
		got := rsp.GetDesired().GetResources()[name].GetResource().AsMap()["spec"].(map[string]any)["forProvider"].(map[string]any)["tags"]
		if diff := cmp.Diff(map[string]any{"existing": "tag", "added": "tag"}, got); diff != "" {
			t.Errorf("f.RunFunction(...): -want %s tags, +got %s tags:\n%s", name, name, diff)
		}
	}
}

func TestRunFunctionOneWarningPerResource(t *testing.T) {
	f := &Function{
		log:    logging.NewNopLogger(),
		ttl:    response.DefaultTTL,
		filter: filters.ResourceFilter{"ec2.aws.upbound.io/VPC": {Spec: "tags", Observed: "tags"}},
	}

	req := &fnv1.RunFunctionRequest{
		Input: resource.MustStructJSON(`{
			"apiVersion": "tag-manger.fn.crossplane.io/v1beta1",
			"kind": "ManagedTags",
			"addTags": [{"type": "FromValue", "tags": {"added": "tag"}}],
			"ignoreTags": [{"type": "FromValue", "keys": ["external"]}],
			"removeTags": [{"type": "FromValue", "keys": ["remove"]}]
		}`),
		Observed: &fnv1.State{
			Composite: &fnv1.Resource{Resource: resource.MustStructJSON(`{
				"apiVersion": "example.crossplane.io/v1",
				"kind": "XNetwork",
				"metadata": {"name": "my-network"}
			}`)},
			Resources: map[string]*fnv1.Resource{
				"broken": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"status": {"atProvider": {"tags": {"external": "tag"}}}
				}`)},
			},
		},
		Desired: &fnv1.State{
			Resources: map[string]*fnv1.Resource{
				// Adding, retaining ignored and removing tags would all fail
				// on this resource for the same reason.
				"broken": {Resource: resource.MustStructJSON(`{
					"apiVersion": "ec2.aws.upbound.io/v1beta1",
					"kind": "VPC",
					"spec": {"forProvider": "invalid"}
				}`)},
			},
		},
	}

	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatalf("f.RunFunction(...): unexpected error: %v", err)
	}

	want := []*fnv1.Result{{
		Severity: fnv1.Severity_SEVERITY_WARNING,
		Message:  `cannot add tags to composed resource "broken": cannot get tags from spec.forProvider.tags: spec.forProvider: not an object`,
		Target:   fnv1.Target_TARGET_COMPOSITE.Enum(),
	}}
	if diff := cmp.Diff(want, rsp.GetResults(), protocmp.Transform()); diff != "" {
		t.Errorf("f.RunFunction(...): -want results, +got results:\n%s", diff)
	}
}

// recordingLogger is a logging.Logger that records every entry, including
// the key/value pairs added with WithValues.
type recordingLogger struct {
	kv      []any
	entries *[]logEntry
}

type logEntry struct {
	msg string
	kv  map[string]any
}

func (l *recordingLogger) Info(msg string, kv ...any)  { l.record(msg, kv) }
func (l *recordingLogger) Debug(msg string, kv ...any) { l.record(msg, kv) }

func (l *recordingLogger) WithValues(kv ...any) logging.Logger {
	l.init()
	return &recordingLogger{kv: append(append([]any{}, l.kv...), kv...), entries: l.entries}
}

func (l *recordingLogger) init() {
	if l.entries == nil {
		l.entries = &[]logEntry{}
	}
}

func (l *recordingLogger) record(msg string, kv []any) {
	l.init()

	all := append(append([]any{}, l.kv...), kv...)
	m := make(map[string]any, len(all)/2)

	for i := 0; i+1 < len(all); i += 2 {
		if k, ok := all[i].(string); ok {
			m[k] = all[i+1]
		}
	}

	*l.entries = append(*l.entries, logEntry{msg: msg, kv: m})
}

func (l *recordingLogger) find(msg string) (map[string]any, bool) {
	l.init()

	for _, e := range *l.entries {
		if e.msg == msg {
			return e.kv, true
		}
	}

	return nil, false
}

func TestIgnoreResource(t *testing.T) {
	type args struct {
		res *resource.DesiredComposed
	}

	cases := map[string]struct {
		reason string
		args   args
		want   bool
	}{
		"NilResource": {
			reason: "Nil Resource returns true",
			args:   args{},
			want:   true,
		},
		"ResourceWithoutLabelOrAnnotation": {
			reason: "A resource without Annotation or Label set to true returns false",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
							},
						},
					}},
				},
			},
			want: false,
		},
		"ResourceWithAnnotationTrue": {
			reason: "A resource with Annotation set to true returns true",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{
						Unstructured: unstructured.Unstructured{
							Object: map[string]any{
								"apiVersion": "example.crossplane.io/v1",
								"kind":       "TagManager",
								"metadata": map[string]any{
									"name": "test-resource",
									"annotations": map[string]any{
										IgnoreResourceAnnotation: "True",
									},
								},
							},
						},
					},
				},
			},
			want: true,
		},
		"ResourceWithAnnotationTrueMixedCase": {
			reason: "Annotation value should support mixed case",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "trUe",
								},
							},
						},
					}},
				},
			},
			want: true,
		},
		"ResourceWithAnnotationFalse": {
			reason: "A resource with the annotation set to not true returns false",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "False",
								},
							},
						},
					}},
				},
			},
			want: false,
		},
		"ResourceWithLabelOnlyTrue": {
			reason: "A resource with only the label (no annotation) set to true should still be ignored for backward compatibility",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"labels": map[string]any{
									IgnoreResourceLabel: "True",
								},
							},
						},
					}},
				},
			},
			want: true,
		},
		"ResourceWithLabelOnlyFalse": {
			reason: "A resource with only the label set to false returns false",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"labels": map[string]any{
									IgnoreResourceLabel: "False",
								},
							},
						},
					}},
				},
			},
			want: false,
		},
		"AnnotationTakesPrecedenceOverLabel_BothTrue": {
			reason: "When both annotation and label are present and set to true, annotation takes precedence (should ignore)",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "True",
								},
								"labels": map[string]any{
									IgnoreResourceLabel: "True",
								},
							},
						},
					}},
				},
			},
			want: true,
		},
		"AnnotationTakesPrecedenceOverLabel_AnnotationFalseLabelTrue": {
			reason: "When annotation is false but label is true, annotation takes precedence (should NOT ignore)",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "False",
								},
								"labels": map[string]any{
									IgnoreResourceLabel: "True",
								},
							},
						},
					}},
				},
			},
			want: false,
		},
		"AnnotationTakesPrecedenceOverLabel_AnnotationTrueLabelFalse": {
			reason: "When annotation is true but label is false, annotation takes precedence (should ignore)",
			args: args{
				res: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "True",
								},
								"labels": map[string]any{
									IgnoreResourceLabel: "False",
								},
							},
						},
					}},
				},
			},
			want: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			res := IgnoreResource(tc.args.res)
			if res != tc.want {
				t.Errorf("%s\nignoreResource(...): -want: %t, +got: %t", tc.reason, tc.want, res)
			}
		})
	}
}
