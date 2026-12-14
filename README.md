# function-tag-manager

`function-tag-manager` is a [Crossplane](https://crossplane.io) function that allows
Platform Operators to manage Cloud tags on managed resources.

AWS, Azure and GCP resources managed by upjet-based providers that support tags
(`labels` on GCP) are supported, and the function can manage tags for both cluster
and namespace-scoped resources.

There several use cases for this Function:

- Allowing external systems to set tags on Crossplane Managed Resources without conflict.
- Adding Common Tags to Resources without having to update every resource in a Composition.
- Allowing users the ability to add their own tags when Requesting new resources.
- Removing tags that have been set earlier in the pipeline by other functions.

## Installing the Function

The function is installed as a Crossplane Package. Apply the following
YAML manifest to your Crossplane cluster.

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Function
metadata:
  name: crossplane-contrib-function-tag-manager
spec:
  package: xpkg.upbound.io/crossplane-contrib/function-tag-manager:v0.9.0
```

## Using this Function in a Composition

This function is designed to be a step in a [Composition Pipeline](https://docs.crossplane.io/latest/concepts/compositions/#use-a-pipeline-of-functions-in-a-composition) after other functions have
created Desired State. Below is an example pipeline step:

```yaml
- step: manage-tags
  functionRef:
    name: crossplane-contrib-function-tag-manager
  input:
    apiVersion: tag-manager.fn.crossplane.io/v1beta1
    kind: ManagedTags
    addTags:
    - type: FromValue
      policy: Replace
      tags: 
        key1: value1
        key2: value2
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.additionalTags
      policy: Replace
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.optionalTags
      policy: Retain
    ignoreTags:
    - type: FromValue
      policy: Replace
      keys:
      - external-tag-1
      - external-tag-2
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.ignoreTagKeysReplace
      policy: Replace
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.ignoreTagKeyRetain
      policy: Retain
```

## Function Inputs

### AddTags

The `addTags` field configures tags that will be added to every resource.

The `FromValue` type indicates that `tags` will be defined in the function input.

The `FromCompositeField` type indicates that the tags will be imported from the Composite Resource manifest.

The `FromEnvironmentFieldPath` type indicates that the tags will be imported from the [Environment](https://docs.crossplane.io/latest/composition/environment-configs/).

```yaml
   addTags:
    - type: FromValue
      policy: Replace
      tags: 
        key1: value1
        key2: value2
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.additionalTags
      policy: Replace
    - type: FromCompositeFieldPath
      fromFieldPath: spec.parameters.optionalTags
      policy: Retain
    - type: FromEnvironmentFieldPath
      fromFieldPath: tags
```

### IgnoreTags

The `ignoreTags` configures Observed tags in the Cloud that Crossplane will "ignore". In most
cases, Crossplane will attempt to manage every field of a resource, and if a difference is calculated
Crossplane will update the resource and remove fields that are not in the Desired state.

There are many Cloud management systems that set tags on Resources. By adding the keys
to those tags in the `ignoreTags` section, the function will populate the Desired state with
the values of the Observed tags for each key defined.

Tag keys to ignore can be defined in `FromValue`, in the Composite/Claim using `FromCompositeFieldPath` or from EnvironmentConfig using `FromEnvironmentFieldPath`

```yaml
ignoreTags:
- type: FromValue
  policy: Replace
  keys:
  - external-tag-1
  - external-tag-2
- type: FromCompositeFieldPath
  fromFieldPath: spec.parameters.ignoreTagKeysReplace
  policy: Replace
- type: FromCompositeFieldPath
  fromFieldPath: spec.parameters.ignoreTagKeysRetain
  policy: Retain
- type: FromEnvironmentFieldPath
  fromFieldPath: ignoreTags
```

Another option for allowing external systems to manage tags is to use the [`initProvider`](https://docs.crossplane.io/latest/concepts/managed-resources/#initprovider) field of a Managed Resource.

### RemoveTags

The function can remove tags defined in the desired state by specifying
`removeTags` and providing an array of keys to delete.

```yaml
  removeTags:
  - type: FromValue
    keys: 
    - fromValue2
  - type: FromCompositeFieldPath
    fromFieldPath: spec.parameters.removeTags
  - type: FromEnvironmentFieldPath
    fromFieldPath: removeTags
```

### TTL

The function tells Crossplane how long it may cache the function's response.
By default this is one minute. Set `ttl` in the input to change it for a
Composition. The value is a Go duration string such as `30s` or `5m`, and
`0s` disables caching. A negative or unparseable value returns a fatal result.

```yaml
  ttl: 5m
```

To change the default for every Composition, start the function with the
`--ttl` flag. A `ttl` in the input overrides it.

```yaml
apiVersion: pkg.crossplane.io/v1beta1
kind: DeploymentRuntimeConfig
metadata:
  name: function-tag-manager
spec:
  deploymentTemplate:
    spec:
      selector: {}
      template:
        spec:
          containers:
          - name: package-runtime
            args:
            - --ttl=5m
```

Reference it from the Function with `spec.runtimeConfigRef.name: function-tag-manager`.

## Tag Policies

When Merging tags, a `Policy` can be set:

- `Replace` (default) in the case the desired and observed tags don't match, the observed value will replace desired.
- `Retain` in the case the desired and observed tags don't match, the desired value will remain.

## Skipping Resources Manually

This function will skip any resource with the `tag-manager.fn.crossplane.io/ignore-resource` Kubernetes annotation set to `True` or `true`:

```yaml
apiVersion: ec2.aws.upbound.io/v1beta1
kind: InternetGateway
metadata:
  annotations:
    tag-manager.fn.crossplane.io/ignore-resource: "True"
  name: my-igw
```

**Note:** Versions v0.7.0 and earlier of the function used a label instead of the annotation to skip a resource. For backward compatibility, the label `tag-manager.fn.crossplane.io/ignore-resource` is still supported. However, if both the annotation and label are present, the annotation takes precedence. Using annotations is the recommended approach as it follows Kubernetes best practices.

## Filtering Resources

This function supports AWS, Azure and GCP resources that allow setting of tags.

Counts below are per resource kind. Starting with the 2.x providers both Cluster-scoped and
Namespace-scoped resources are supported, so each kind has two Custom Resource Definitions
(for example `ec2.aws.upbound.io/Instance` and `ec2.aws.m.upbound.io/Instance`) and two entries
in the generated filter.

### AWS Resources

A scan of the v2.7.0 AWS provider shows that 539 resource kinds support tags and 493 do not.

The AWS Provider CRDs were scanned using [`cmd/generator/main.go`](cmd/generator/main.go) to generate the list in [filters/zz_provider-upjet-aws.go](filters/zz_provider-upjet-aws.go).

### Azure Resources

A scan of the v2.7.0 Azure provider shows that 294 resource kinds support tags and 475 do not. Both
Cluster-scoped (`azure.upbound.io`) and Namespace-scoped (`azure.m.upbound.io`) API groups are supported.

The Azure Provider CRDs were scanned using the same generator to create the list in [filters/zz_provider-upjet-azure.go](filters/zz_provider-upjet-azure.go).

**Note:** As of v0.9.0 the filters are generated from provider v2.7.0 CRDs, and a small number of
resources are newly classified as taggable. If you manage `cloudfront/Function`,
`ec2/VPCIpamPoolCidrAllocation`, or `cognitiveservices/AccountRaiBlocklist`, upgrade the AWS or
Azure provider to at least v2.7.0 — older providers will reject the tags field with a Kubernetes
API validation error.

### GCP Resources

GCP calls tags `labels`, so for GCP resources the function reads and writes `spec.forProvider.labels`
(and `status.atProvider.labels` for `ignoreTags`). The function's inputs are unchanged: `addTags`,
`ignoreTags` and `removeTags` apply to the labels in a resource's `spec.forProvider`. Labels differ from
tags elsewhere in two ways, which are described below: GCP checks the labels you add, and labels set
outside Crossplane are not managed by the provider.

A scan of the v3.1.0 GCP provider shows that 112 managed resource kinds have both a `labels` map and a
`status.atProvider.labels` map, which `ignoreTags` reads, and 308 do not. The same kinds are supported in both the
Cluster-scoped (`gcp.upbound.io`) and Namespace-scoped (`gcp.m.upbound.io`) API groups. Each scope also has
`ProviderConfig` kinds, which don't manage resources and are never changed.

Two of the 112 kinds are not managed, in either scope: `monitoring/NotificationChannel`, whose `labels`
hold the channel's configuration, and `cloudidentity/Group`, whose `labels` are a small set of fixed keys.
They are excluded in code (`allProviders()` in [filters/filter.go](filters/filter.go)), so regenerating the
filter doesn't undo it. The function manages the other 110 kinds in each scope.

The GCP Provider CRDs were scanned using the same generator, with `--field=labels --observed-field=labels`, to create the list in [filters/zz_provider-upjet-gcp.go](filters/zz_provider-upjet-gcp.go).

Some things to be aware of:

- Only the `labels` field is managed. A few GCP resources name the field differently, such as
  `userLabels` on `monitoring` resources and `resourceLabels` on `container/Cluster`. These
  resources are not managed by this function. Likewise, the `tags` fields on some GCP resources are
  network tags or resource manager tags, not labels, and are never changed.
- GCP has requirements for labels, and the function checks the labels it adds to GCP resources
  against them: keys are 1 to 63 characters, start with a lowercase letter, and, like values,
  contain only lowercase letters (international characters are allowed), numbers, underscores and
  dashes. Values can be empty and are at most 63 characters. A resource can have at most 64 labels
  in its desired spec. The limit covers only the labels in the desired spec, not every label on the
  GCP resource, which can also have labels set outside Crossplane or added by the provider, and
  some kinds have a lower limit of their own. If a label breaks a requirement, the function returns a fatal result that names the composed
  resource, the label and the requirement, and no resources are changed by that step. This applies
  to every GCP resource in the Composition, so a key such as `Environment` that is fine for AWS will
  stop the pipeline when it is added to a GCP resource. Only labels that the function would write
  are checked: a label that is retained, overwritten by `ignoreTags` or removed by `removeTags` is
  not. Labels that were already on the resource before the function ran are not checked, but they
  count towards the limit of 64. The limit is only checked when the function increases the number
  of labels, so a resource that already has more than 64 labels isn't failed by a step that changes
  nothing. AWS and Azure tags are not validated.
- GCP `labels` are non-authoritative: the provider manages only the keys in its configuration, so
  labels that are set on a resource outside of Crossplane are kept, and don't cause drift, without
  `ignoreTags`. This is different from AWS tags. `status.atProvider.labels` reports the current value
  in GCP of the keys that are in the configuration, so `ignoreTags` works for keys that the function
  also sets. It can't see a key that already exists on the resource but isn't in the configuration yet,
  so the first write of such a key sets the function's value. `removeTags` can only remove labels from
  the desired spec. It can't remove labels set outside Crossplane, because the provider doesn't manage
  them.

### Regenerating Filters

To regenerate the resource filters for all providers:

```shell
cd filters
go generate ./...
```

This will clone the provider repositories, scan their CRDs, and regenerate the filter files.

The generator looks for the `spec.forProvider.tags` field by default. Use the `--field` flag to scan
for a different field when a provider doesn't call it `tags`; the field name is written to the
generated filter so the function knows which field to manage for that provider's resources.

Some providers report the tags that exist on the external resource in a different field than the one
they accept tags in. `ignoreTags` reads the existing tags from `status.atProvider`, so pass
`--observed-field` to read them from that field instead. It defaults to the value of `--field`. GCP
doesn't need it: see [GCP Resources](#gcp-resources). When `--observed-field` is set, a resource is only marked as supporting tags if
its CRD has both `spec.forProvider.<field>` and `status.atProvider.<observed-field>`. Both flags must be a
single field name, not a dotted path.

## Developing this Function

```shell
# Run code generation - see input/generate.go
$ go generate ./...

# Run tests
$ go test -cover ./...
ok      github.com/crossplane-contrib/function-tag-manager      0.535s  coverage: 66.9% of statements
ok      github.com/crossplane-contrib/function-tag-manager/cmd/generator        1.012s  coverage: 44.3% of statements
        github.com/crossplane-contrib/function-tag-manager/cmd/generator/render         coverage: 0.0% of statements
        github.com/crossplane-contrib/function-tag-manager/filters              coverage: 0.0% of statements
        github.com/crossplane-contrib/function-tag-manager/input/v1beta1                coverage: 0.0% of statements

# Lint the code
$ docker run --rm -v $(pwd):/app -v ~/.cache/golangci-lint/v2.12.2:/root/.cache -w /app golangci/golangci-lint:v2.12.2 golangci-lint run
0 issues.

# Build a Docker image - see Dockerfile
$ docker build .
```

## Testing this Function

To test this function, it can be run locally in debug mode:

```shell
# Run your Function in insecure mode
go run . --insecure --debug
```

Once your Function is running, in another window you can use the `render` command.

```shell
# Install Crossplane CLI
$ curl -sL https://raw.githubusercontent.com/crossplane/crossplane/master/install.sh | XP_CHANNEL=stable sh
```

To build the function, run:

```shell
docker build . --tag=function-tag-manager
```

Please note that this command builds an image for your local computer architecture.
In general, Crossplane projects build images for linux/amd64 and linux/arm64.
See the Github [ci.yaml](.github/workflows/ci.yml) workflow for an example.

Next create the Crossplane Package, embedding the function we just built:

```shell
crossplane xpkg build -f package --embed-runtime-image=function-tag-manager -o function-tag-manager.xpkg
```

I use the `up` binary to push to the [Upbound Marketplace](https://marketplace.upbound.io)

```shell
up xpkg push xpkg.upbound.io/crossplane-contrib/function-tag-manager:v0.9.0 -f function-tag-manager.xpkg
```
