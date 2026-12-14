package filters

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestNewResourceFilter(t *testing.T) {
	got, err := NewResourceFilter()
	if err != nil {
		t.Fatalf("NewResourceFilter(): %v", err)
	}

	cases := map[string]struct {
		reason    string
		groupKind string
		want      TagFields
		wantOK    bool
		// wantRules is whether the resource's tags have rules. Func values can't
		// be compared, so only whether rules are set is checked.
		wantRules bool
	}{
		"AWSSupported": {
			reason:    "Resources that support tags map to the tags field",
			groupKind: "acm.aws.upbound.io/Certificate",
			want:      TagFields{Spec: "tags", Observed: "tags"},
			wantOK:    true,
		},
		"AWSUnsupported": {
			reason:    "Resources that don't support tags are absent",
			groupKind: "acmpca.aws.upbound.io/Certificate",
		},
		"AzureSupported": {
			reason:    "Azure resources that support tags map to the tags field",
			groupKind: "analysisservices.azure.upbound.io/Server",
			want:      TagFields{Spec: "tags", Observed: "tags"},
			wantOK:    true,
		},
		"GCPSupported": {
			reason:    "GCP resources that support labels map to the labels field",
			groupKind: "storage.gcp.upbound.io/Bucket",
			want:      TagFields{Spec: "labels", Observed: "labels"},
			wantOK:    true,
			wantRules: true,
		},
		"GCPNamespacedSupported": {
			reason:    "Namespaced GCP resources map to the labels field",
			groupKind: "storage.gcp.m.upbound.io/Bucket",
			want:      TagFields{Spec: "labels", Observed: "labels"},
			wantOK:    true,
			wantRules: true,
		},
		"GCPUnsupported": {
			reason:    "GCP resources without a labels field are absent",
			groupKind: "storage.gcp.upbound.io/BucketACL",
		},
		"GCPUserLabels": {
			reason:    "GCP resources that name the field userLabels are not managed",
			groupKind: "monitoring.gcp.upbound.io/AlertPolicy",
		},
		"GCPResourceLabels": {
			reason:    "GCP resources that name the field resourceLabels are not managed",
			groupKind: "container.gcp.upbound.io/Cluster",
		},
		"GCPLabelsNotAMap": {
			reason:    "GCP resources whose labels field is not a map are not managed",
			groupKind: "monitoring.gcp.upbound.io/MetricDescriptor",
		},
		"GCPNotificationChannel": {
			reason:    "monitoring/NotificationChannel's labels hold its configuration, not GCP labels",
			groupKind: "monitoring.gcp.upbound.io/NotificationChannel",
		},
		"GCPNamespacedNotificationChannel": {
			reason:    "The namespaced NotificationChannel is excluded too",
			groupKind: "monitoring.gcp.m.upbound.io/NotificationChannel",
		},
		"GCPGroup": {
			reason:    "cloudidentity/Group's labels are fixed keys, not GCP labels",
			groupKind: "cloudidentity.gcp.upbound.io/Group",
		},
		"GCPNamespacedGroup": {
			reason:    "The namespaced cloudidentity Group is excluded too",
			groupKind: "cloudidentity.gcp.m.upbound.io/Group",
		},
		"Unknown": {
			reason:    "Unknown resources are absent",
			groupKind: "example.crossplane.io/Unknown",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fields, ok := got[tc.groupKind]
			if ok != tc.wantOK {
				t.Errorf("%s\nNewResourceFilter()[%q]: ok = %v, want %v", tc.reason, tc.groupKind, ok, tc.wantOK)
			}

			if diff := cmp.Diff(tc.want, fields, cmpopts.IgnoreFields(TagFields{}, "Rules")); diff != "" {
				t.Errorf("%s\nNewResourceFilter()[%q]: -want, +got:\n%s", tc.reason, tc.groupKind, diff)
			}

			if gotRules := fields.Rules != nil; gotRules != tc.wantRules {
				t.Errorf("%s\nNewResourceFilter()[%q]: has rules = %v, want %v", tc.reason, tc.groupKind, gotRules, tc.wantRules)
			}
		})
	}
}

func TestNewResourceFilterRules(t *testing.T) {
	rules := Rules{MaxTags: 3}

	got, err := newResourceFilter(
		NewProviderFilter("tags", map[string]bool{"ec2.aws.upbound.io/VPC": true}),
		NewProviderFilter("labels", map[string]bool{
			"storage.gcp.upbound.io/Bucket":    true,
			"storage.gcp.upbound.io/BucketACL": false,
		}).WithRules(rules),
	)
	if err != nil {
		t.Fatalf("newResourceFilter(...): %v", err)
	}

	if got["ec2.aws.upbound.io/VPC"].Rules != nil {
		t.Error("newResourceFilter(...): a provider without rules should not have any")
	}

	r := got["storage.gcp.upbound.io/Bucket"].Rules
	if r == nil || r.MaxTags != 3 {
		t.Errorf("newResourceFilter(...): rules for a resource = %v, want the provider's rules", r)
	}

	if _, ok := got["storage.gcp.upbound.io/BucketACL"]; ok {
		t.Error("newResourceFilter(...): a resource that doesn't support tags should be absent")
	}
}

func TestNewResourceFilterFields(t *testing.T) {
	cases := map[string]struct {
		reason    string
		providers []ProviderFilter
		want      ResourceFilter
		wantErr   bool
	}{
		"PerProviderFields": {
			reason: "Each provider's resources map to that provider's field",
			providers: []ProviderFilter{
				NewProviderFilter("tags", map[string]bool{
					"ec2.aws.upbound.io/VPC":             true,
					"ec2.aws.upbound.io/VPCEndpointRule": false,
				}),
				NewProviderFilter("labels", map[string]bool{
					"storage.gcp.upbound.io/Bucket":    true,
					"storage.gcp.upbound.io/BucketACL": false,
				}),
			},
			want: ResourceFilter{
				"ec2.aws.upbound.io/VPC":        {Spec: "tags", Observed: "tags"},
				"storage.gcp.upbound.io/Bucket": {Spec: "labels", Observed: "labels"},
			},
		},
		"ObservedField": {
			reason: "A provider can read existing tags from a different field",
			providers: []ProviderFilter{
				NewProviderFilter("labels", map[string]bool{
					"storage.gcp.upbound.io/Bucket": true,
				}).WithObservedField("effectiveLabels"),
			},
			want: ResourceFilter{
				"storage.gcp.upbound.io/Bucket": {Spec: "labels", Observed: "effectiveLabels"},
			},
		},
		"ObservedFieldDefaultsToField": {
			reason: "An empty ObservedField is the same as Field",
			providers: []ProviderFilter{
				{Field: "labels", Resources: map[string]bool{"storage.gcp.upbound.io/Bucket": true}},
			},
			want: ResourceFilter{
				"storage.gcp.upbound.io/Bucket": {Spec: "labels", Observed: "labels"},
			},
		},
		"EmptyField": {
			reason: "A provider without a field would write tags to spec.forProvider.",
			providers: []ProviderFilter{
				NewProviderFilter("", map[string]bool{"storage.gcp.upbound.io/Bucket": true}),
				NewProviderFilter("tags", map[string]bool{"ec2.aws.upbound.io/VPC": true}),
			},
			wantErr: true,
		},
		"DottedField": {
			reason: "A dotted field is a path, not a field",
			providers: []ProviderFilter{
				NewProviderFilter("foo.bar", map[string]bool{"storage.gcp.upbound.io/Bucket": true}),
			},
			wantErr: true,
		},
		"InvalidObservedField": {
			reason: "A provider with an invalid observed field is an error",
			providers: []ProviderFilter{
				NewProviderFilter("labels", map[string]bool{"storage.gcp.upbound.io/Bucket": true}).WithObservedField("a.b"),
			},
			wantErr: true,
		},
		"DuplicateResource": {
			reason: "A resource listed by more than one provider is ambiguous",
			providers: []ProviderFilter{
				NewProviderFilter("tags", map[string]bool{"storage.gcp.upbound.io/Bucket": true}),
				NewProviderFilter("labels", map[string]bool{"storage.gcp.upbound.io/Bucket": true}),
			},
			wantErr: true,
		},
		"DuplicateUnsupportedResource": {
			reason: "A resource is ambiguous even if a provider says it doesn't support tags",
			providers: []ProviderFilter{
				NewProviderFilter("tags", map[string]bool{"storage.gcp.upbound.io/Bucket": true}),
				NewProviderFilter("labels", map[string]bool{"storage.gcp.upbound.io/Bucket": false}),
			},
			wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := newResourceFilter(tc.providers...)
			if (err != nil) != tc.wantErr {
				t.Fatalf("%s\nnewResourceFilter(): err = %v, wantErr %v", tc.reason, err, tc.wantErr)
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s\nnewResourceFilter(): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestValidateField(t *testing.T) {
	cases := map[string]struct {
		field   string
		wantErr bool
	}{
		"Tags":         {field: "tags"},
		"CamelCase":    {field: "effectiveLabels"},
		"Underscore":   {field: "my_tags"},
		"Empty":        {field: "", wantErr: true},
		"Dotted":       {field: "foo.bar", wantErr: true},
		"Bracketed":    {field: "foo[0]", wantErr: true},
		"Quote":        {field: `ta"gs`, wantErr: true},
		"Space":        {field: "my tags", wantErr: true},
		"LeadingDigit": {field: "1tags", wantErr: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateField(tc.field)
			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateField(%q): err = %v, wantErr %v", tc.field, err, tc.wantErr)
			}
		})
	}
}

func TestProviderFilterWithoutResources(t *testing.T) {
	original := NewProviderFilter("labels", map[string]bool{
		"storage.gcp.upbound.io/Bucket":   true,
		"example.gcp.upbound.io/Excluded": true,
	})

	got := original.WithoutResources("example.gcp.upbound.io/Excluded", "example.gcp.upbound.io/NotListed")

	if got.Resources["example.gcp.upbound.io/Excluded"] {
		t.Error("WithoutResources(...): an excluded resource should not support tags")
	}

	if !got.Resources["storage.gcp.upbound.io/Bucket"] {
		t.Error("WithoutResources(...): other resources should be unchanged")
	}

	if !original.Resources["example.gcp.upbound.io/Excluded"] {
		t.Error("WithoutResources(...): the original ProviderFilter should not be modified")
	}
}
