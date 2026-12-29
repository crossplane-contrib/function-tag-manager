package main

import (
	"testing"

	"github.com/crossplane-contrib/function-tag-manager/input/v1beta1"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/resource/composite"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
)

func TestResolveAddTags(t *testing.T) {
	fieldPath := "spec.additionalTags"
	optionalFieldPath := "spec.optionalTags"

	envFieldPathRetain := "tagsRetain"
	envFieldPathReplace := "tagsReplace"

	type args struct {
		in  []v1beta1.AddTag
		oxr *resource.Composite
		env *unstructured.Unstructured
	}

	type want struct {
		tu TagUpdater
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"EmptyInput": {
			reason: "With no input should return an empty TagUpdater",
			args: args{
				in: []v1beta1.AddTag{},
			},
			want: want{TagUpdater{}},
		},
		"SimpleFromValue": {
			reason: "TagUpdater should be populated correctly from simple values",
			args: args{
				in: []v1beta1.AddTag{
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"retain": "me", "retain2": "me2"}, Policy: "Retain"},
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"replace": "me"}, Policy: "Replace"},
				},
			},
			want: want{TagUpdater{
				Replace: v1beta1.Tags{"replace": "me"},
				Retain:  v1beta1.Tags{"retain": "me", "retain2": "me2"},
			}},
		},
		"DefaultReplace": {
			reason: "By default tags are replaced",
			args: args{
				in: []v1beta1.AddTag{
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"retain": "me", "retain2": "me2"}, Policy: "Retain"},
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"replace": "me"}},
				},
			},
			want: want{TagUpdater{
				Replace: v1beta1.Tags{"replace": "me"},
				Retain:  v1beta1.Tags{"retain": "me", "retain2": "me2"},
			}},
		},
		"MissingValues": {
			reason: "With missing values should populate keys only",
			args: args{
				in: []v1beta1.AddTag{
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"retain": "", "retain2": ""}, Policy: "Retain"},
					{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"replace": "me"}},
				},
			},
			want: want{TagUpdater{
				Replace: v1beta1.Tags{"replace": "me"},
				Retain:  v1beta1.Tags{"retain": "", "retain2": ""},
			}},
		},
		"ValuesFromComposite": {
			reason: "Test getting tags from XR field Path",
			args: args{
				in: []v1beta1.AddTag{
					{
						FromFieldPath: &fieldPath,
						Type:          v1beta1.FromCompositeFieldPath,
					},
					{
						FromFieldPath: &optionalFieldPath,
						Type:          v1beta1.FromCompositeFieldPath,
						Policy:        "Retain",
					},
					{
						Type: v1beta1.FromValue,
						Tags: v1beta1.Tags{"replace": "me"},
					},
				},
				oxr: &resource.Composite{
					Resource: &composite.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
						"apiVersion": "example.crossplane.io/v1",
						"kind":       "XR",
						"metadata": map[string]any{
							"name": "test-resource",
							"annotations": map[string]any{
								IgnoreResourceAnnotation: "False",
							},
						},
						"spec": map[string]any{
							"additionalTags": map[string]any{
								"fromField":  "fromXR",
								"fromField2": "fromXR2",
							},
							"optionalTags": map[string]any{
								"optionalKey":  "fromXR",
								"optionalKey2": "fromXR2",
							},
						},
					}}},
				},
			},
			want: want{
				TagUpdater{
					Replace: v1beta1.Tags{"fromField": "fromXR", "fromField2": "fromXR2", "replace": "me"},
					Retain:  v1beta1.Tags{"optionalKey": "fromXR", "optionalKey2": "fromXR2"},
				},
			},
		},
		"ValuesFromEnvironment": {
			reason: "Test getting tags from Environment field Path",
			args: args{
				in: []v1beta1.AddTag{
					{
						FromFieldPath: &envFieldPathReplace,
						Type:          v1beta1.FromEnvironmentFieldPath,
					},
					{
						FromFieldPath: &envFieldPathRetain,
						Type:          v1beta1.FromEnvironmentFieldPath,
						Policy:        v1beta1.ExistingTagPolicyRetain,
					},
				},
				oxr: &resource.Composite{},
				env: &unstructured.Unstructured{Object: map[string]any{
					"tagsRetain": map[string]any{
						"tag1": "retain",
					},
					"tagsReplace": map[string]any{
						"tag2": "replace",
					},
				}},
			},

			want: want{
				TagUpdater{
					Replace: v1beta1.Tags{"tag2": "replace"},
					Retain:  v1beta1.Tags{"tag1": "retain"},
				},
			},
		},
	}
	log := logging.NewNopLogger()

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, errs := ResolveAddTags(log, tc.args.in, tc.args.oxr, tc.args.env)
			if len(errs) != 0 {
				t.Errorf("%s\nResolveAddTags(): unexpected errors: %v", tc.reason, errs)
			}

			if diff := cmp.Diff(tc.want.tu, got); diff != "" {
				t.Errorf("%s\nfResolveAddTags(): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestAddTags(t *testing.T) {
	type args struct {
		desired *resource.DesiredComposed
		tu      TagUpdater
	}

	type want struct {
		desired *resource.DesiredComposed
		err     error
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"ResourceNoTags": {
			reason: "A basic Test of merging and dealing with a resource with no tags",
			args: args{
				desired: &resource.DesiredComposed{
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
				tu: TagUpdater{
					Replace: v1beta1.Tags{"fromField": "fromXR", "fromField2": "fromXR2", "replace": "me"},
					Retain:  v1beta1.Tags{"optionalKey": "fromXR", "optionalKey2": "fromXR2"},
				},
			},
			want: want{
				desired: &resource.DesiredComposed{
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
							"spec": map[string]any{
								"forProvider": map[string]any{
									"tags": map[string]any{
										"fromField":    string("fromXR"),
										"fromField2":   string("fromXR2"),
										"optionalKey":  string("fromXR"),
										"optionalKey2": string("fromXR2"),
										"replace":      string("me"),
									},
								},
							},
						},
					}},
				},
				err: nil,
			},
		},
		"NoTagsToMerge": {
			reason: "With no tags to merge the resource shouldn't be modified, even if spec.forProvider is malformed",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec":       map[string]any{"forProvider": "invalid"},
						},
					}},
				},
				tu: TagUpdater{},
			},
			want: want{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec":       map[string]any{"forProvider": "invalid"},
						},
					}},
				},
				err: nil,
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := MergeTags(tc.args.desired, tc.args.tu, "tags")

			if diff := cmp.Diff(tc.want.desired, tc.args.desired); diff != "" {
				t.Errorf("%s\nfAddTags(): -want err, +got err:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestResolveIgnoreTags(t *testing.T) {
	ignoreReplacePath := "spec.ignoreTagsReplace"
	ignoreRetainPath := "spec.ignoreTagsRetain"

	envReplacePath := "ignoreTagsReplace"
	envRetainPath := "ignoreTagsRetain"

	type args struct {
		in       []v1beta1.IgnoreTag
		oxr      *resource.Composite
		observed *resource.ObservedComposed
		env      *unstructured.Unstructured
	}

	type want struct {
		tu *TagUpdater
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"ReturnNilOnMissingStatus": {
			reason: "With empty Observed Status return Nil",
			args:   args{},
			want:   want{nil},
		},

		"EmptyInput": {
			reason: "With no input should return an empty TagUpdater",
			args: args{
				in:  []v1beta1.IgnoreTag{},
				oxr: &resource.Composite{},
				observed: &resource.ObservedComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "ManagedResource",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "False",
								},
							},
							"status": map[string]any{
								"atProvider": map[string]any{
									"tags": map[string]any{
										"replaceField1": "fromObserved",
										"replaceField2": "fromObserved2",
										"retainField1":  "fromObserveRetain",
									},
								},
							},
						},
					}},
				},
			},
			want: want{&TagUpdater{}},
		},
		"CorrectlyReadInput": {
			reason: "Read IgnoreTag fields and correctly populate TagUpdater",
			args: args{
				in: []v1beta1.IgnoreTag{
					{
						Type: v1beta1.FromValue,
						Keys: []string{"replaceField1", "replaceField2"},
					},
					{
						Type:   v1beta1.FromValue,
						Keys:   []string{"retainField1"},
						Policy: v1beta1.ExistingTagPolicyRetain,
					},
					{
						Type:          v1beta1.FromCompositeFieldPath,
						FromFieldPath: &ignoreReplacePath,
						Policy:        v1beta1.ExistingTagPolicyReplace,
					},
					{
						Type:          v1beta1.FromCompositeFieldPath,
						FromFieldPath: &ignoreRetainPath,
						Policy:        v1beta1.ExistingTagPolicyRetain,
					},
				},
				oxr: &resource.Composite{
					Resource: &composite.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
						"apiVersion": "example.crossplane.io/v1",
						"kind":       "XR",
						"metadata": map[string]any{
							"name": "test-resource",
						},
						"spec": map[string]any{
							"ignoreTagsReplace": []string{
								"XRKey",
							},
							"ignoreTagsRetain": []string{
								"XROptionalKey",
								"XROptionalKey2",
							},
						},
					}}},
				},
				observed: &resource.ObservedComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "ManagedResource",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "False",
								},
							},
							"status": map[string]any{
								"atProvider": map[string]any{
									"tags": map[string]any{
										"replaceField1":  "fromObserved",
										"replaceField2":  "fromObserved2",
										"retainField1":   "fromObserveRetain",
										"XRKey":          "definedInXR",
										"XROptionalKey":  "definedInXR2",
										"XROptionalKey2": "definedInXROptional2",
										"unusedField":    "unused",
									},
								},
							},
						},
					}},
				},
			},
			want: want{
				&TagUpdater{
					Replace: v1beta1.Tags{
						"XRKey":         "definedInXR",
						"replaceField1": "fromObserved",
						"replaceField2": "fromObserved2",
					},
					Retain: v1beta1.Tags{
						"XROptionalKey":  "definedInXR2",
						"XROptionalKey2": "definedInXROptional2",
						"retainField1":   "fromObserveRetain",
					},
				},
			},
		},
		"ValuesFromEnvironment": {
			reason: "Test ignoring tags from Environment field Path",
			args: args{
				in: []v1beta1.IgnoreTag{
					{
						Type:          v1beta1.FromEnvironmentFieldPath,
						FromFieldPath: &envReplacePath,
						Policy:        v1beta1.ExistingTagPolicyReplace,
					},
					{
						Type:          v1beta1.FromEnvironmentFieldPath,
						FromFieldPath: &envRetainPath,
						Policy:        v1beta1.ExistingTagPolicyRetain,
					},
				},
				oxr: &resource.Composite{},
				observed: &resource.ObservedComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "ManagedResource",
							"metadata": map[string]any{
								"name": "test-resource",
								"annotations": map[string]any{
									IgnoreResourceAnnotation: "False",
								},
							},
							"status": map[string]any{
								"atProvider": map[string]any{
									"tags": map[string]any{
										"replaceEnvKey": "fromEnvReplace",
										"retainEnvKey":  "fromEnvRetain",
										"retainEnvKey2": "fromEnvRetain2",
										"unusedField":   "unused",
									},
								},
							},
						},
					}},
				},
				env: &unstructured.Unstructured{Object: map[string]any{
					"ignoreTagsReplace": []string{
						"replaceEnvKey",
					},
					"ignoreTagsRetain": []string{
						"retainEnvKey",
						"retainEnvKey2",
					},
				}},
			},
			want: want{
				&TagUpdater{
					Replace: v1beta1.Tags{
						"replaceEnvKey": "fromEnvReplace",
					},
					Retain: v1beta1.Tags{
						"retainEnvKey":  "fromEnvRetain",
						"retainEnvKey2": "fromEnvRetain2",
					},
				},
			},
		},
	}

	log := logging.NewNopLogger()

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tu, errs := ResolveIgnoreTags(log, tc.args.in, tc.args.oxr, tc.args.observed, tc.args.env, "tags")
			if len(errs) != 0 {
				t.Errorf("%s\nResolveIgnoreTags(): unexpected errors: %v", tc.reason, errs)
			}

			if diff := cmp.Diff(tc.want.tu, tu); diff != "" {
				t.Errorf("%s\nfResolveAddTags(): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestResolveRemoveTags(t *testing.T) {
	fieldPath := "spec.removeTags"

	envFieldPath := "removeTags"

	type args struct {
		in  []v1beta1.RemoveTag
		oxr *resource.Composite
		env *unstructured.Unstructured
	}

	type want struct {
		keys []string
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"EmptyInput": {
			reason: "With no input should return an empty TagUpdater",
			args: args{
				in: []v1beta1.RemoveTag{},
			},
			want: want{
				keys: []string{},
			},
		},
		"SimpleFromValue": {
			reason: "Keys should be populated correctly from simple values",
			args: args{
				in: []v1beta1.RemoveTag{
					{
						Type: v1beta1.FromValue,
						Keys: []string{
							"key1",
							"key2",
						},
					},
					{
						Type: v1beta1.FromValue,
						Keys: []string{
							"key3",
							"key4",
						},
					},
				},
			},
			want: want{
				keys: []string{"key1", "key2", "key3", "key4"},
			},
		},
		"ValuesFromComposite": {
			reason: "Test getting keys from XR field Path",
			args: args{
				in: []v1beta1.RemoveTag{
					{
						Type:          v1beta1.FromCompositeFieldPath,
						FromFieldPath: &fieldPath,
					},
					{
						Type: v1beta1.FromValue,
						Keys: []string{
							"key1",
							"key2",
						},
					},
				},
				oxr: &resource.Composite{
					Resource: &composite.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
						"apiVersion": "example.crossplane.io/v1",
						"kind":       "XR",
						"metadata": map[string]any{
							"name": "test-resource",
							"annotations": map[string]any{
								IgnoreResourceAnnotation: "False",
							},
						},
						"spec": map[string]any{
							"removeTags": []string{
								"fromXR1",
								"fromXR2",
							},
						},
					}}},
				},
			},
			want: want{
				keys: []string{"fromXR1", "fromXR2", "key1", "key2"},
			},
		},
		"ValuesFromEnvironment": {
			reason: "Test getting keys from Environment field Path",
			args: args{
				in: []v1beta1.RemoveTag{
					{
						Type:          v1beta1.FromEnvironmentFieldPath,
						FromFieldPath: &envFieldPath,
					},
				},
				oxr: &resource.Composite{},
				env: &unstructured.Unstructured{Object: map[string]any{
					"removeTags": []string{
						"fromEnv1",
						"fromEnv2",
					},
				}},
			},
			want: want{
				keys: []string{"fromEnv1", "fromEnv2"},
			},
		},
	}
	log := logging.NewNopLogger()

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, errs := ResolveRemoveTags(log, tc.args.in, tc.args.oxr, tc.args.env)
			if len(errs) != 0 {
				t.Errorf("%s\nResolveRemoveTags(): unexpected errors: %v", tc.reason, errs)
			}

			if diff := cmp.Diff(tc.want.keys, got, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("%s\nfResolveRemoveTags(): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestRemoveTags(t *testing.T) {
	type args struct {
		desired *resource.DesiredComposed
		keys    []string
	}

	type want struct {
		desired *resource.DesiredComposed
		err     error
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"ResourceNoTags": {
			reason: "A resource with no tags should be a no-op",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{
						Unstructured: unstructured.Unstructured{
							Object: map[string]any{
								"apiVersion": "example.crossplane.io/v1",
								"kind":       "TagManager",
								"metadata": map[string]any{
									"name": "test-resource",
									"annotations": map[string]any{
										IgnoreResourceAnnotation: "False",
									},
								},
								"spec": map[string]any{
									"forProvider": map[string]any{
										"region": "eu-south",
									},
								},
							},
						},
					},
				},
				keys: []string{"key1", "key2"},
			},
			want: want{
				desired: &resource.DesiredComposed{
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
							"spec": map[string]any{
								"forProvider": map[string]any{
									"region": "eu-south",
								},
							},
						},
					}},
				},
				err: nil,
			},
		},
		"RemoveAllTags": {
			reason: "Remove all tags correctly",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{
						Unstructured: unstructured.Unstructured{
							Object: map[string]any{
								"apiVersion": "example.crossplane.io/v1",
								"kind":       "TagManager",
								"metadata": map[string]any{
									"name": "test-resource",
									"annotations": map[string]any{
										IgnoreResourceAnnotation: "False",
									},
								},
								"spec": map[string]any{
									"forProvider": map[string]any{
										"region": "eu-south",
										"tags": map[string]any{
											"key1": "value1",
											"key2": "value2",
										},
									},
								},
							},
						},
					},
				},
				keys: []string{"key1", "key2"},
			},
			want: want{
				desired: &resource.DesiredComposed{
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
							"spec": map[string]any{
								"forProvider": map[string]any{
									"region": "eu-south",
									"tags":   map[string]any{},
								},
							},
						},
					}},
				},
				err: nil,
			},
		},
		"RemoveSomeTags": {
			reason: "Remove all tags correctly",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{
						Unstructured: unstructured.Unstructured{
							Object: map[string]any{
								"apiVersion": "example.crossplane.io/v1",
								"kind":       "TagManager",
								"metadata": map[string]any{
									"name": "test-resource",
									"annotations": map[string]any{
										IgnoreResourceAnnotation: "False",
									},
								},
								"spec": map[string]any{
									"forProvider": map[string]any{
										"region": "eu-south",
										"tags": map[string]any{
											"key1": "value1",
											"key2": "value2",
											"key3": "keep",
										},
									},
								},
							},
						},
					},
				},
				keys: []string{"key1", "key2"},
			},
			want: want{
				desired: &resource.DesiredComposed{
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
							"spec": map[string]any{
								"forProvider": map[string]any{
									"region": "eu-south",
									"tags": map[string]any{
										"key3": "keep",
									},
								},
							},
						},
					}},
				},
				err: nil,
			},
		},
		"ForProviderNotAnObject": {
			reason: "A spec.forProvider that isn't an object should return an error and leave the resource unchanged",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec":       map[string]any{"forProvider": "invalid"},
						},
					}},
				},
				keys: []string{"key1"},
			},
			want: want{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec":       map[string]any{"forProvider": "invalid"},
						},
					}},
				},
				err: cmpopts.AnyError,
			},
		},
		"TagsNotAMap": {
			reason: "A tags field that isn't a map should return an error and leave the resource unchanged",
			args: args{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec": map[string]any{"forProvider": map[string]any{
								"tags": []any{map[string]any{"key": "key1", "value": "value1"}},
							}},
						},
					}},
				},
				keys: []string{"key1"},
			},
			want: want{
				desired: &resource.DesiredComposed{
					Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
						Object: map[string]any{
							"apiVersion": "example.crossplane.io/v1",
							"kind":       "TagManager",
							"spec": map[string]any{"forProvider": map[string]any{
								"tags": []any{map[string]any{"key": "key1", "value": "value1"}},
							}},
						},
					}},
				},
				err: cmpopts.AnyError,
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := RemoveTags(tc.args.desired, tc.args.keys, "tags")

			if diff := cmp.Diff(tc.want.desired, tc.args.desired); diff != "" {
				t.Errorf("%s\nfAddTags(): -want err, +got err:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("%s\nf.RunFunction(...): -want err, +got err:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestCustomField(t *testing.T) {
	const field = "labels"

	log := logging.NewNopLogger()

	desired := &resource.DesiredComposed{
		Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "example.crossplane.io/v1",
				"kind":       "ManagedResource",
				"metadata": map[string]any{
					"name": "test-resource",
				},
				"spec": map[string]any{
					"forProvider": map[string]any{
						"labels": map[string]any{
							"existing": "label",
							"remove":   "me",
						},
					},
				},
			},
		}},
	}

	observed := &resource.ObservedComposed{
		Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "example.crossplane.io/v1",
				"kind":       "ManagedResource",
				"metadata": map[string]any{
					"name": "test-resource",
				},
				"status": map[string]any{
					"atProvider": map[string]any{
						"labels": map[string]any{
							"ignored": "fromObserved",
						},
						"tags": map[string]any{
							"ignored": "notALabel",
						},
					},
				},
			},
		}},
	}

	wantTU := &TagUpdater{Replace: v1beta1.Tags{"ignored": "fromObserved"}}

	tu, _ := ResolveIgnoreTags(log, []v1beta1.IgnoreTag{{Type: v1beta1.FromValue, Keys: []string{"ignored"}}}, &resource.Composite{}, observed, nil, field)
	if diff := cmp.Diff(wantTU, tu); diff != "" {
		t.Errorf("ResolveIgnoreTags(): -want, +got:\n%s", diff)
	}

	err := MergeTags(desired, TagUpdater{Replace: v1beta1.Tags{"added": "label"}}, field)
	if err != nil {
		t.Errorf("MergeTags(): unexpected error: %v", err)
	}

	err = MergeTags(desired, *tu, field)
	if err != nil {
		t.Errorf("MergeTags(): unexpected error: %v", err)
	}

	err = RemoveTags(desired, []string{"remove"}, field)
	if err != nil {
		t.Errorf("RemoveTags(): unexpected error: %v", err)
	}

	want := map[string]any{
		"spec": map[string]any{
			"forProvider": map[string]any{
				"labels": map[string]any{
					"existing": "label",
					"added":    "label",
					"ignored":  "fromObserved",
				},
			},
		},
	}

	got := map[string]any{"spec": desired.Resource.Object["spec"]}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("spec.forProvider: -want, +got:\n%s", diff)
	}
}

// errStrings returns the messages of errs, so tests can compare them.
func errStrings(errs []error) []string {
	out := make([]string, 0, len(errs))
	for _, err := range errs {
		out = append(out, err.Error())
	}

	return out
}

// testXR returns a composite resource with the supplied spec.
func testXR(spec map[string]any) *resource.Composite {
	return &resource.Composite{
		Resource: &composite.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "example.crossplane.io/v1",
			"kind":       "XR",
			"spec":       spec,
		}}},
	}
}

func TestResolveAddTagsFieldPathErrors(t *testing.T) {
	path := "spec.tags"

	type want struct {
		tu   TagUpdater
		errs []string
	}

	cases := map[string]struct {
		reason string
		in     []v1beta1.AddTag
		oxr    *resource.Composite
		env    *unstructured.Unstructured
		want   want
	}{
		"FieldNotFound": {
			reason: "A fromFieldPath that doesn't exist should be skipped without an error, because it's often optional",
			in: []v1beta1.AddTag{
				{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &path},
				{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"from": "value"}},
			},
			oxr:  testXR(map[string]any{}),
			want: want{tu: TagUpdater{Replace: v1beta1.Tags{"from": "value"}}},
		},
		"CompositeFieldWrongType": {
			reason: "A composite fromFieldPath that isn't a map of tags should return an error and be skipped",
			in: []v1beta1.AddTag{
				{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &path},
				{Type: v1beta1.FromValue, Tags: v1beta1.Tags{"from": "value"}},
			},
			oxr: testXR(map[string]any{"tags": "not-a-map"}),
			want: want{
				tu:   TagUpdater{Replace: v1beta1.Tags{"from": "value"}},
				errs: []string{`cannot resolve addTags[0]: cannot read composite resource field "spec.tags": cannot unmarshal value from JSON: json: cannot unmarshal string into Go value of type v1beta1.Tags`},
			},
		},
		"EnvironmentFieldWrongType": {
			reason: "An environment fromFieldPath that isn't a map of tags should return an error and be skipped",
			in:     []v1beta1.AddTag{{Type: v1beta1.FromEnvironmentFieldPath, FromFieldPath: &path, Policy: v1beta1.ExistingTagPolicyRetain}},
			env:    &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"tags": []any{"a"}}}},
			want: want{
				errs: []string{`cannot resolve addTags[0]: cannot read environment field "spec.tags": cannot unmarshal value from JSON: json: cannot unmarshal array into Go value of type v1beta1.Tags`},
			},
		},
		"MissingFromFieldPath": {
			reason: "A field path type without a fromFieldPath should return an error rather than panic",
			in:     []v1beta1.AddTag{{Type: v1beta1.FromCompositeFieldPath}},
			oxr:    testXR(map[string]any{}),
			want: want{
				errs: []string{"cannot resolve addTags[0]: fromFieldPath is required when type is FromCompositeFieldPath"},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tu, errs := ResolveAddTags(logging.NewNopLogger(), tc.in, tc.oxr, tc.env)

			if diff := cmp.Diff(tc.want.tu, tu, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("%s\nResolveAddTags(): -want tags, +got tags:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.errs, errStrings(errs), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("%s\nResolveAddTags(): -want errors, +got errors:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestResolveIgnoreTagsFieldPathErrors(t *testing.T) {
	path := "spec.ignore"

	observed := &resource.ObservedComposed{
		Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "example.crossplane.io/v1",
			"kind":       "ManagedResource",
			"status": map[string]any{"atProvider": map[string]any{"tags": map[string]any{
				"fromValue": "observed",
			}}},
		}}},
	}

	in := []v1beta1.IgnoreTag{
		{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &path},
		{Type: v1beta1.FromValue, Keys: []string{"fromValue"}},
	}

	tu, errs := ResolveIgnoreTags(logging.NewNopLogger(), in, testXR(map[string]any{"ignore": "not-a-list"}), observed, nil, "tags")

	// The entry that can't be read is skipped. The other entries still apply.
	want := &TagUpdater{Replace: v1beta1.Tags{"fromValue": "observed"}}
	if diff := cmp.Diff(want, tu, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("ResolveIgnoreTags(): -want tags, +got tags:\n%s", diff)
	}

	wantErrs := []string{`cannot resolve ignoreTags[0]: cannot read composite resource field "spec.ignore": cannot unmarshal value from JSON: json: cannot unmarshal string into Go value of type []string`}
	if diff := cmp.Diff(wantErrs, errStrings(errs)); diff != "" {
		t.Errorf("ResolveIgnoreTags(): -want errors, +got errors:\n%s", diff)
	}
}

func TestResolveRemoveTagsFieldPaths(t *testing.T) {
	xrPath := "spec.removeA"
	envPath := "removeB"
	badPath := "spec.bad"

	type want struct {
		keys []string
		errs []string
	}

	cases := map[string]struct {
		reason string
		in     []v1beta1.RemoveTag
		oxr    *resource.Composite
		env    *unstructured.Unstructured
		want   want
	}{
		"MultipleFieldPaths": {
			reason: "Keys from every fromFieldPath entry should be removed, not just the last entry's",
			in: []v1beta1.RemoveTag{
				{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &xrPath},
				{Type: v1beta1.FromEnvironmentFieldPath, FromFieldPath: &envPath},
			},
			oxr:  testXR(map[string]any{"removeA": []any{"a1", "a2"}}),
			env:  &unstructured.Unstructured{Object: map[string]any{"removeB": []any{"b1"}}},
			want: want{keys: []string{"a1", "a2", "b1"}},
		},
		"FailedEntryDoesNotReusePreviousKeys": {
			reason: "An entry that can't be read should be skipped, not reuse the previous entry's keys",
			in: []v1beta1.RemoveTag{
				{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &xrPath},
				{Type: v1beta1.FromCompositeFieldPath, FromFieldPath: &badPath},
			},
			oxr: testXR(map[string]any{"removeA": []any{"a1"}, "bad": "not-a-list"}),
			want: want{
				keys: []string{"a1"},
				errs: []string{`cannot resolve removeTags[1]: cannot read composite resource field "spec.bad": cannot unmarshal value from JSON: json: cannot unmarshal string into Go value of type []string`},
			},
		},
		"MissingFromFieldPath": {
			reason: "A field path type without a fromFieldPath should return an error rather than panic",
			in:     []v1beta1.RemoveTag{{Type: v1beta1.FromEnvironmentFieldPath}},
			want: want{
				errs: []string{"cannot resolve removeTags[0]: fromFieldPath is required when type is FromEnvironmentFieldPath"},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			keys, errs := ResolveRemoveTags(logging.NewNopLogger(), tc.in, tc.oxr, tc.env)

			if diff := cmp.Diff(tc.want.keys, keys, cmpopts.EquateEmpty(), cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("%s\nResolveRemoveTags(): -want keys, +got keys:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.errs, errStrings(errs), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("%s\nResolveRemoveTags(): -want errors, +got errors:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestMergeTagsFieldNotAMap(t *testing.T) {
	original := []any{map[string]any{"key": "existing", "value": "tag"}}
	desired := &resource.DesiredComposed{
		Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "example.crossplane.io/v1",
			"kind":       "TagManager",
			"spec":       map[string]any{"forProvider": map[string]any{"tags": original}},
		}}},
	}

	err := MergeTags(desired, TagUpdater{Replace: v1beta1.Tags{"added": "tag"}}, "tags")
	if err == nil {
		t.Errorf("MergeTags(): want error for a tags field that isn't a map, got nil")
	}

	// The existing tags shouldn't be overwritten.
	got := desired.Resource.Object["spec"].(map[string]any)["forProvider"].(map[string]any)["tags"]
	if diff := cmp.Diff(original, got); diff != "" {
		t.Errorf("MergeTags(): -want tags, +got tags:\n%s", diff)
	}
}
