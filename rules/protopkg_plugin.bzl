load("@build_stack_rules_proto//rules:providers.bzl", "ProtoRepositoryInfo")
load("@io_bazel_rules_docker//container:container.bzl", "container_image")
load("@io_bazel_rules_docker//container:layer.bzl", "container_layer")
load("@io_bazel_rules_docker//container:providers.bzl", "PushInfo")
load("@io_bazel_rules_docker//container:push.bzl", "container_push")
load("//rules:providers.bzl", "ProtoPluginInfo")
load("@build_stack_rules_proto//rules:proto_repository_info.bzl", "proto_repository_info")

def _protopkg_plugin_impl(ctx):
    proto_repository_info = ctx.attr.proto_repository[ProtoRepositoryInfo]
    push_info = ctx.attr.container[PushInfo]

    args = ctx.actions.args()
    args.add("-proto_repository_host", proto_repository_info.source_host)
    args.add("-proto_repository_owner", proto_repository_info.source_owner)
    args.add("-proto_repository_repo", proto_repository_info.source_repo)
    args.add("-proto_repository_commit", proto_repository_info.source_commit)
    args.add("-proto_repository_root", proto_repository_info.source_prefix)
    args.add("-proto_plugin_language", ctx.attr.language)
    args.add("-proto_plugin_name", ctx.label.name)
    args.add("-image_entrypoint", ctx.attr.entrypoint)
    args.add("-image_registry", push_info.registry)
    args.add("-image_repository", push_info.repository)
    args.add("-image_digest_file", push_info.digest.path)

    # print(" args:", args)

    inputs = [push_info.digest]

    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [args] + ["-proto_out", ctx.outputs.proto.path],
        inputs = inputs,
        outputs = [ctx.outputs.proto],
    )

    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [args] + ["-json_out", ctx.outputs.json.path],
        inputs = inputs,
        outputs = [ctx.outputs.json],
    )

    return [
        DefaultInfo(
            files = depset([ctx.outputs.proto]),
        ),
        OutputGroupInfo(
            json = depset([ctx.outputs.json]),
        ),
        ProtoPluginInfo(
            label = ctx.label,
            output_file = ctx.outputs.proto,
        ),
        push_info,
    ]

_protopkg_plugin = rule(
    implementation = _protopkg_plugin_impl,
    attrs = {
        "proto_repository": attr.label(
            mandatory = True,
            providers = [ProtoRepositoryInfo],
        ),
        "entrypoint": attr.string(
            mandatory = True,
        ),
        "language": attr.string(
            mandatory = True,
        ),
        "container": attr.label(
            doc = "the container_push rule label that provides a digest",
            mandatory = True,
            providers = [PushInfo],
        ),
        "_tool": attr.label(
            default = str(Label("//cmd/protopkg_plugin")),
            executable = True,
            cfg = "exec",
        ),
    },
    outputs = {
        "proto": "%{name}.pkg.pb",
        "json": "%{name}.pkg.json",
    },
)

def protopkg_plugin(**kwargs):
    name = kwargs.pop("name")
    tool = kwargs.pop("tool")
    registry = kwargs.pop("registry", "us.gcr.io/bzlio-260121")
    format = kwargs.pop("format", "Docker")
    repo = kwargs.pop("repository")

    name_repo = name + "_repo"
    name_layer = name + "_layer"
    name_image = name + "_image"
    name_container = name + "_container"

    proto_repository_info(
        name = name_repo,
        sha256 = repo["sha256"],
        source_commit = repo["commit"],
        source_host = repo["host"],
        source_owner = repo["owner"],
        source_prefix = repo["prefix"],
        source_repo = repo["name"],
    )

    container_layer(
        name = name_layer,
        files = [tool],
    )

    container_image(
        name = name_image,
        layers = [name_layer],
    )

    container_push(
        name = name_container,
        format = format,
        image = name_image,
        registry = registry,
        repository = "frontier/plugin/" + name,
        tag = "latest",
    )

    _protopkg_plugin(
        name = name,
        container = name_container,
        entrypoint = "tool",
        proto_repository = name_repo,
        **kwargs
    )
