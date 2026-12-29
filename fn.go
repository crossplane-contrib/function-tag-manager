package main

import (
	"context"
	"strings"
	"time"

	"github.com/crossplane-contrib/function-tag-manager/filters"
	"github.com/crossplane-contrib/function-tag-manager/input/v1beta1"
	fncontext "github.com/crossplane/function-sdk-go/context"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/response"
	"google.golang.org/protobuf/types/known/durationpb"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/fieldpath"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
)

// Function manages tags on composed resources based on configuration rules.
type Function struct {
	fnv1.FunctionRunnerServiceServer

	log logging.Logger
	ttl time.Duration
	// filter determines which composed resources support tags, and which
	// fields hold them. It's built once, rather than on every request.
	filter filters.ResourceFilter
}

// NewFunction returns a Function that manages tags on the resources in the
// built-in resource filter, and caches its responses for ttl unless the input
// overrides it. It returns an error if the built-in resource filter is invalid.
func NewFunction(log logging.Logger, ttl time.Duration) (*Function, error) {
	filter, err := filters.NewResourceFilter()
	if err != nil {
		return nil, errors.Wrap(err, "cannot build resource filter")
	}

	return &Function{log: log, ttl: ttl, filter: filter}, nil
}

// RunFunction runs the Function.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	f.log.Info("Running Function", "tag-manager", req.GetMeta().GetTag())

	rsp := response.To(req, f.ttl)

	in := &v1beta1.ManagedTags{}

	err := request.GetInput(req, in)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get Function input from %T", req))
		return rsp, nil
	}

	err = validateInput(in)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "invalid Function input"))
		return rsp, nil
	}

	ttl, err := resolveTTL(in.TTL, f.ttl)
	if err != nil {
		response.Fatal(rsp, err)
		return rsp, nil
	}

	rsp.Meta.Ttl = durationpb.New(ttl)

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get observed composite resource from %T", req))
		return rsp, nil
	}

	log := f.log.WithValues(
		"xr-apiversion", oxr.Resource.GetAPIVersion(),
		"xr-kind", oxr.Resource.GetKind(),
		"xr-name", oxr.Resource.GetName(),
	)

	env := &unstructured.Unstructured{}
	if v, ok := request.GetContextKey(req, fncontext.KeyEnvironment); ok {
		err := resource.AsObject(v.GetStructValue(), env)
		if err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot get Composition environment from %T context key %q", req, fncontext.KeyEnvironment))
			return rsp, nil
		}

		log.Debug("Loaded Composition environment from Function context", "context-key", fncontext.KeyEnvironment)
	}

	// Process all the AddTags into 2 groups based on Policy: Replace or Retain
	// we also need to resolve any tags coming from a Composite fieldpath
	additionalTags, errs := ResolveAddTags(log, in.AddTags, oxr, env)
	for _, err := range errs {
		response.Warning(rsp, err)
	}

	// The composed resources that actually exist.
	observedComposed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get observed composed resources from %T", req))
		return rsp, nil
	}

	// The composed resources desired by any previous Functions in the pipeline.
	desiredComposed, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot get desired composed resources from %T", req))
		return rsp, nil
	}

	// Resolve tags to remove once for all resources (doesn't depend on individual resources)
	removeTags, errs := ResolveRemoveTags(log, in.RemoveTags, oxr, env)
	for _, err := range errs {
		response.Warning(rsp, err)
	}

	// Ignore tags are resolved for each resource, but their fromFieldPath
	// lookups don't depend on the resource. Warn about each failure once,
	// rather than once per resource.
	ignoreWarned := map[string]bool{}

	for name, desired := range desiredComposed {
		if IgnoreResource(desired) {
			log.Debug("skipping resource due to ignore annotation or label", "resource", string(name), "gvk", desired.Resource.GroupVersionKind().String())
			continue
		}

		fields, ok := ManagedField(desired, f.filter)
		if !ok {
			log.Debug("skipping resource that doesn't support tags", "resource", string(name), "gvk", desired.Resource.GroupVersionKind().String())
			continue
		}

		// Ignore tags only if there is an existing Composed resource with tags in the status
		var ignoreTags *TagUpdater

		if observed, ok := observedComposed[name]; ok {
			var errs []error

			ignoreTags, errs = ResolveIgnoreTags(log, in.IgnoreTags, oxr, &observed, env, fields.Observed)
			for _, err := range errs {
				if !ignoreWarned[err.Error()] {
					ignoreWarned[err.Error()] = true
					response.Warning(rsp, err)
				}
			}
		}

		err := updateTags(name, desired, fields.Spec, additionalTags, ignoreTags, removeTags)
		if err != nil {
			log.Debug("error updating tags", "resource", string(name), "error", err.Error())
			response.Warning(rsp, err)
		}
	}

	err = response.SetDesiredComposedResources(rsp, desiredComposed)
	if err != nil {
		response.Fatal(rsp, errors.Wrapf(err, "cannot set desired composed resources in %T", rsp))
		return rsp, nil
	}

	log.Debug("Successfully processed tags")

	return rsp, nil
}

// updateTags adds tags to, retains ignored tags on, and removes tags from the
// named desired composed resource's spec.forProvider field. An update fails
// when that field can't be read or written. Later updates would fail for the
// same reason, so it returns the first failure rather than try them all.
func updateTags(name resource.Name, desired *resource.DesiredComposed, field string, add TagUpdater, ignore *TagUpdater, remove []string) error {
	err := MergeTags(desired, add, field)
	if err != nil {
		return errors.Wrapf(err, "cannot add tags to composed resource %q", name)
	}

	if ignore != nil {
		err = MergeTags(desired, *ignore, field)
		if err != nil {
			return errors.Wrapf(err, "cannot retain ignored tags on composed resource %q", name)
		}
	}

	err = RemoveTags(desired, remove, field)
	if err != nil {
		return errors.Wrapf(err, "cannot remove tags from composed resource %q", name)
	}

	return nil
}

// validateInput returns an error if an addTags, ignoreTags or removeTags entry
// reads from a field path but doesn't say which one.
func validateInput(in *v1beta1.ManagedTags) error {
	for i, t := range in.AddTags {
		err := validateFromFieldPath(t.GetType(), t.FromFieldPath)
		if err != nil {
			return errors.Wrapf(err, "addTags[%d]", i)
		}
	}

	for i, t := range in.IgnoreTags {
		err := validateFromFieldPath(t.GetType(), t.FromFieldPath)
		if err != nil {
			return errors.Wrapf(err, "ignoreTags[%d]", i)
		}
	}

	for i, t := range in.RemoveTags {
		err := validateFromFieldPath(t.GetType(), t.FromFieldPath)
		if err != nil {
			return errors.Wrapf(err, "removeTags[%d]", i)
		}
	}

	return nil
}

// validateFromFieldPath returns an error if t reads from a field path and path
// is unset or empty.
func validateFromFieldPath(t v1beta1.TagManagerType, path *string) error {
	if t != v1beta1.FromCompositeFieldPath && t != v1beta1.FromEnvironmentFieldPath {
		return nil
	}

	if path == nil || *path == "" {
		return errors.Errorf("fromFieldPath is required when type is %s", t)
	}

	return nil
}

// resolveTTL returns the TTL set in the Function input, or def if the input
// doesn't set one. The input TTL is a Go duration string such as "5m".
func resolveTTL(ttl string, def time.Duration) (time.Duration, error) {
	if ttl == "" {
		return def, nil
	}

	dur, err := time.ParseDuration(ttl)
	if err != nil {
		return 0, errors.Wrap(err, "cannot parse ttl")
	}

	if dur < 0 {
		return 0, errors.New("ttl duration cannot be negative")
	}

	return dur, nil
}

// IgnoreResource whether this resource has a label or annotation set to ignore.
// If the annotation is present, it takes precedence over the label.
func IgnoreResource(dc *resource.DesiredComposed) bool {
	if dc == nil {
		return true
	}

	annotations := dc.Resource.GetAnnotations()

	// Check annotation first - if present, it takes precedence
	aval, ok := annotations[IgnoreResourceAnnotation]
	if ok {
		return strings.EqualFold(aval, "true")
	}

	// Fall back to label for backward compatibility
	var labels map[string]any

	err := fieldpath.Pave(dc.Resource.Object).GetValueInto("metadata.labels", &labels)
	if err != nil {
		return false
	}

	val, ok := labels[IgnoreResourceLabel].(string)
	if ok && strings.EqualFold(val, "true") {
		return true
	}

	return false
}
