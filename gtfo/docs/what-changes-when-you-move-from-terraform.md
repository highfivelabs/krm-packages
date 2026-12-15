# What changes when you move from Terraform

## Data sources

A Kubernetes Resource Model (KRM) object describes the state you want.
A controller keeps working to make the live resource match that state.
A KRM object gives the controller values to use. It has no Terraform-style
data source that can run a new lookup. Bundt pins the objects a plan
delivers so they match what you reviewed. A fresh lookup at delivery
could give a different answer each time and change what the same plan
delivers.

![A pinned value, a Component output and a channel feed a Bundt plan. The plan delivers pinned KRM objects.](../../design/architecture/terraform-migration-values.svg)

*A pin supplies a value, a wire supplies another Component’s output,
and a channel proposes a new plan when a version changes.*

### Pin a stable fact

Terraform looks up an existing VPC by its `Name` tag. On import, gtfo
uses the VPC ID recorded on the security group in state. It reports the
data source and leaves out the lookup. Keep the VPC name and the
Terraform data source address beside the ID when you review the import.

<table>
<tr><th>Terraform HCL</th><th>Imported KRM YAML (excerpt)</th></tr>
<tr><td>

```hcl
data "aws_vpc" "shared" {
  tags = { Name = "shared-network" }
}

resource "aws_security_group" "app" {
  name   = "app"
  vpc_id = data.aws_vpc.shared.id
}
```

</td><td>

```yaml
kind: SecurityGroup
spec:
  name: app
  # shared-network (data.aws_vpc.shared)
  vpcID: vpc-0123456789abcdef0
```

</td></tr>
</table>

**Default:** Keep the recorded value for stable facts such as account IDs,
project IDs and existing networks. Check it against the resource you
meant to use. Keep the pin if another team still manages the resource.

The design uses inventory to watch pinned resources. A missing VPC or a
changed tag would prompt you to check the pin. The ID stays pinned until
you change the input.

### Wire an output inside one StackInstance

The app root reads a VPC ID from the network root’s remote state. gtfo
can identify that link when the backend matches one imported root. The
first plan keeps the ID from state. After adoption, if both Components
are in one StackInstance, check that the network output gives the same
ID. Then use the link below in the StackTemplate and remove the literal
override from the StackInstance in a new plan.

<table>
<tr><th>Terraform HCL (excerpts)</th><th>Bundt YAML after wiring (excerpt)</th></tr>
<tr><td>

```hcl
# network root (uses the S3 backend below)
output "id" {
  value = aws_vpc.network.id
}

# app root
data "terraform_remote_state" "net" {
  backend = "s3"
  config = {
    bucket = "example-tf-state"
    key    = "network.tfstate"
    region = "us-east-1"
  }
}

resource "aws_security_group" "app" {
  name   = "app"
  vpc_id = data.terraform_remote_state.net.outputs.id
}
```

</td><td>

```yaml
kind: StackTemplate
spec:
  components:
    app:
      inputs:
        vpc_id: ${components.network.outputs.id}
```

</td></tr>
</table>

The reference orders `app` after `network`, so the StackTemplate needs no
`dependsOn`. gtfo writes `dependsOn` only where a Component must wait for
another and no value reference says so, such as a Terraform `depends_on`,
or an input that stays a literal.

Unresolved links and links across StackInstances stay pinned. Cross-stack
`uses` is planned. Once the resource is adopted and its output is shared,
Bundt would propose a plan to move the consumer from the pin to that output.

If a value must stay live and has no supported channel or output, keep
that dependency in Terraform until you have another way to supply it.
Review data source findings even when the imported resource already has
the value it needs.

## Floating references

An `aws_ami` lookup with `most_recent` picks a newer image when one
matches. The first import pins the image ID recorded on the instance in
state. Where a channel supports the image, use it to propose a new plan
when the next image is available. The proposed plan pins that new ID.

<table>
<tr><th>Terraform HCL</th><th>Imported KRM YAML (excerpt)</th></tr>
<tr><td>

```hcl
data "aws_ami" "app" {
  owners      = ["self"]
  most_recent = true

  filter {
    name   = "name"
    values = ["app-*"]
  }
}

resource "aws_instance" "app" {
  ami           = data.aws_ami.app.id
  instance_type = "t3.micro"
}
```

</td><td>

```yaml
kind: Instance
spec:
  imageID: ami-0123456789abcdef0
  instanceType: t3.micro
```

</td></tr>
</table>

**Default:** Keep the deployed value pinned. Use a channel where
supported to propose updates. Each proposal pins the new version. You
can review it and promote it through your Environments.

Edge floating is a separate, opt-in design for fields that can update
in place. Where supported, a controller can follow a version constraint
and update the resource without a new Bundt plan. Changing an EC2
instance’s AMI requires replacing the instance, so the design blocks
edge floating for that field at plan time. Keep the AMI pinned and plan
the replacement explicitly.

## Pinned plans

A Bundt plan records the versions it resolves and shows the Kubernetes
objects it will deliver. Approval delivers those objects as shown.

For example, a plan shows an EC2 instance with
`imageID: ami-0123456789abcdef0`. If the channel publishes
`ami-0fedcba9876543210` before you approve, the first plan still delivers
`ami-0123456789abcdef0`. A separate plan shows the new ID and lets you
review the replacement before it happens.

**Default:** Start with a plan that adopts the existing resources.
Review the diff and run the no-change comparison before the first
apply. Keep Terraform ownership until the handoff is ready. Then stop
Terraform from applying to the resources Bundt takes over.

## Fields another controller manages

Terraform’s `ignore_changes` skips changes to a field during updates.
In Bundt, identify the controller that will own the field in Kubernetes.
On the component's entry in the StackInstance, declare the field in
`spec.components.<name>.fieldOwners`. A Package can also list
`fieldOwners` as defaults for every component built from it. Each entry
names the resource `kind`, the field `path`, the `owner` (the controller
that manages the field) and a `reason`. Bundt leaves the field out of what
it applies and hashes. It never shows the field as drift, and the plan lists
each path it left out. An entry with an `until` date ends on that date,
which suits an `ignore_changes` rule you mean to remove.

For example, Terraform can ignore changes to a Deployment’s replica count.
In Bundt, name the field in `fieldOwners` with the HorizontalPodAutoscaler
(HPA) as its owner, and configure the HPA to set it.

<table>
<tr><th>Terraform HCL (excerpt)</th><th>Bundt StackInstance YAML (excerpt)</th></tr>
<tr><td>

```hcl
resource "kubernetes_deployment_v1" "app" {
  lifecycle {
    ignore_changes = [spec[0].replicas]
  }
}
```

</td><td>

```yaml
kind: StackInstance
spec:
  components:
    app:
      fieldOwners:
        - kind: Deployment
          path: spec.replicas
          owner: horizontal-pod-autoscaler
          reason: The HPA sets the replica count.
```

</td></tr>
</table>

Check that the HPA targets the Deployment. On creation, Kubernetes
defaults an omitted replica count to one until the HPA sets it. Check
that this initial count is safe for the app.

For a `ValidatingWebhookConfiguration` with one webhook, configure
cert-manager’s CA injector to fill `caBundle` and add this entry to
`fieldOwners`. Use a separate indexed path for each webhook the injector
manages, or `[*]` for every webhook.

```yaml
- kind: ValidatingWebhookConfiguration
  path: webhooks[0].clientConfig.caBundle
  owner: ca-injector
  reason: cert-manager injects the CA bundle.
```

**Default:** Review every `ignore_changes` rule before adoption. Decide
who should own the field and check the resulting plan. Keep the
resource under its existing management if you cannot hand over the
field safely.

## How gtfo groups your resources

A Component is one part you deploy, such as a database or a web service.
A StackTemplate describes the Components that run together and how they
connect. A StackInstance runs a specific version of that template in one
Environment.

When gtfo reads an estate, it starts with one Component per root or
Terragrunt unit. Roots that share a module can share a Package. A direct
state import can also split a root by its module calls. When directory
groups use the same Packages with the same links, gtfo can make one
StackTemplate and a StackInstance for each group. A database and a web
service in QA, staging and production can become one template and three
instances.

**Default:** Keep the proposed group when the same team owns the parts
and changes them together. Review near matches and mixed groups before
sharing a template. A Component with its own owner or release schedule
can stand on its own in Bundt. Before the first apply, check who owns
each group and where it runs. Replace any placeholder Team or
Environment in the [structure map](../README.md#the-structure-map-and-the-ledger-bnd-469).

## Conversion gaps

Some Terraform resources or fields have no KRM mapping. Terraform-only
helpers, such as tasks that wait or run a check, may need a different
home. Kubernetes objects can usually stay as manifests in the
Component that owns them. gtfo lists what it could not carry in its
conversion report.

**Default:** Leave an unsupported resource in Terraform until you have
a tested KRM mapping. Check related dependencies before handing over
the rest. Review any deposed instances separately. A deposed instance
is an older copy Terraform still tracks after a replacement, and gtfo
leaves it out of adoption.
