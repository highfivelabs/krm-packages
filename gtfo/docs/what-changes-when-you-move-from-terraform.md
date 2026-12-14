# What changes when you move from Terraform

## Data sources

Kubernetes Resource Model (KRM) has no Terraform-style data sources.
Terraform can run a lookup again when it makes a plan. An import starts
with the value your state already records for the resource that uses it.
That value becomes a literal input. It is pinned to the time of the
import. gtfo reports the data source and leaves its lookup out of the
import.

Keep the readable name or tag and where you got the value beside the
pin. For example, keep the existing VPC's name and the Terraform data
source address beside its ID.

**Default:** Keep the recorded value for stable facts such as account IDs,
project IDs and existing networks. Check it against the resource you
meant to use. Keep the pin if another team still manages the resource.

The design uses inventory to watch pinned resources. A missing resource
or a changed tag would prompt you to check the pin. The value stays
pinned until you change the input.

If both Components are in one StackInstance, you can wire the consumer's
input to an output the producer exposes. gtfo can identify simple
Terraform remote-state links in that case when the backend uniquely
matches an imported root. Unresolved links and links across
StackInstances stay pinned. Cross-stack `uses` is planned. Once the
resource is adopted and its output is shared, Bundt would propose a plan
to move the consumer from the pin to that output.

For a value that must stay live and has no supported channel or output,
keep that dependency in Terraform until you have another way to supply
it. Review data source findings even when the imported resource already
has the value it needs.

## Floating references

A “latest image” lookup has a different job. The value is meant to
change. Keep the exact image from state for the first import. Decide how
new images should reach each Environment after that.

**Default:** Keep the deployed value pinned. Use a channel where
supported to propose updates. Each proposal pins the new version. You
can review it and promote it through your Environments.

Edge floating is a separate, opt-in design for fields that can update
in place. Where supported, a controller follows a constraint and
updates the resource when the source moves. Each move happens without
a new Bundt plan. The import starts pinned, including for Terraform
lookups that use `most_recent`.

The design blocks floating at plan time on fields that can only change
by replacing the resource. An EC2 instance's AMI is one example. Keep
the field pinned and plan the replacement explicitly.

## Pinned plans

A Bundt plan records the versions it resolves and shows the Kubernetes
objects it will deliver. Approval delivers those objects as shown.
A newer release after plan creation leaves the approved plan unchanged.
An update from a channel comes through a new plan.

**Default:** Start with a plan that adopts the existing resources.
Review the diff and run the no-change comparison before the first
apply. Keep Terraform ownership until the handoff is ready. Then stop
Terraform from applying to the resources Bundt takes over.

## No ignore_changes

Bundt has no equivalent to Terraform's `ignore_changes`. The
Kubernetes controller reconciles the fields it manages. If another
controller owns a field, use a supported way to give it that field.
For example, let an autoscaler own the replica count. Check the chart
and controller before leaving a field out. Omitting a field can cause
the controller to apply a default.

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
