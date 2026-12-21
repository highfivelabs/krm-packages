# Terragrunt reference architecture replay

This fixture takes eight units from the
[pinned public survey tree](https://github.com/antonbabenko/terragrunt-reference-architecture/tree/1c414c7b5fcd8b9e5d6f4b18116aefd38325a2ae).
It retains their paths, module sources and dependency topology. The local
`aws-data` source uses a relative path. The inputs retain references needed to
draw the dependency edges. Backend settings and deployment values are omitted.

The root `.gtfo.yaml` declares three StackInstances. One selects an entire ECR
subtree, one selects ACM units in both regions with a glob, and one lists
the remaining network directories in Europe. The ALB in the network stack
depends on a certificate in a separate stack.

To regenerate the map and diagrams, copy `source` to a temporary directory
named `terragrunt-reference-architecture`, then run the following from that
copy and move the three files from `import/` to `golden/`.

```sh
gtfo structure --estate . --out import/map.yaml
gtfo structure diagram --estate . --map import/map.yaml
```

The test compares the map, Excalidraw and SVG bytes. The replay uses source
only and runs entirely offline.
