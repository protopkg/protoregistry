package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/go-github/github"
	"github.com/gregjones/httpcache"
	"github.com/gregjones/httpcache/diskcache"
	pppb "github.com/stackb/apis/build/stack/protobuf/package/v1alpha2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type flagName string

const (
	protoRepositoryHostFlagName   flagName = "proto_repository_host"
	protoRepositoryOwnerFlagName  flagName = "proto_repository_owner"
	protoRepositoryRepoFlagName   flagName = "proto_repository_repo"
	protoRepositoryCommitFlagName flagName = "proto_repository_commit"
	protoRepositoryRootFlagName   flagName = "proto_repository_root"
	imageEntrypointFlagName       flagName = "image_entrypoint"
	imageRegistryFlagName         flagName = "image_registry"
	imageRepositoryFlagName       flagName = "image_repository"
	imageDigestFileFlagName       flagName = "image_digest_file"
	protoPluginLanguageFlagName   flagName = "proto_plugin_language"
	protoPluginNameFlagName       flagName = "proto_plugin_name"
	protoOutputFileFlagName       flagName = "proto_out"
	jsonOutputFileFlagName        flagName = "json_out"
)

var (
	protoRepositoryHost   = flag.String(string(protoRepositoryHostFlagName), "", "value of the proto_repository.host")
	protoRepositoryOwner  = flag.String(string(protoRepositoryOwnerFlagName), "", "value of the proto_repository.owner")
	protoRepositoryRepo   = flag.String(string(protoRepositoryRepoFlagName), "", "value of the proto_repository.repo")
	protoRepositoryCommit = flag.String(string(protoRepositoryCommitFlagName), "", "value of the proto_repository.commit")
	protoRepositoryRoot   = flag.String(string(protoRepositoryRootFlagName), "", "value of the proto_repository.root")
	imageEntrypoint       = flag.String(string(imageEntrypointFlagName), "", "value of the image entrypoint setting")
	imageRegistry         = flag.String(string(imageRegistryFlagName), "", "value of the image registry setting")
	imageRepository       = flag.String(string(imageRepositoryFlagName), "", "value of the image repository setting")
	imageDigestFile       = flag.String(string(imageDigestFileFlagName), "", "value of the image digest file setting")
	protoPluginLanguage   = flag.String(string(protoPluginLanguageFlagName), "", "plugin language")
	protoPluginName       = flag.String(string(protoPluginNameFlagName), "", "plugin name")
	protoOutputFile       = flag.String(string(protoOutputFileFlagName), "", "path of file to write the generated proto file")
	jsonOutputFile        = flag.String(string(jsonOutputFileFlagName), "", "path of file to write the generated json file")
)

func main() {
	if err := run(); err != nil {
		fmt.Println(err)
	}
}

func run() error {
	flag.Parse()

	ListFiles(".")

	archive, err := makeProtoArchive()
	if err != nil {
		return err
	}

	digest, err := readImageDigestFile(imageDigestFileFlagName, *imageDigestFile)
	if err != nil {
		return err
	}

	pkg, err := makeProtoPlugin(archive, digest)
	if err != nil {
		return err
	}

	if *protoOutputFile != "" {
		if err := writeProtoOutputFile(pkg, *protoOutputFile); err != nil {
			return err
		}
	}
	if *jsonOutputFile != "" {
		if err := writeJsonOutputFile(pkg, *jsonOutputFile); err != nil {
			return err
		}
	}

	return nil
}

func makeProtoArchive() (*pppb.ProtoArchive, error) {
	if *protoRepositoryHost == "" {
		return nil, errorFlagRequired(protoRepositoryHostFlagName)
	}
	if *protoRepositoryOwner == "" {
		return nil, errorFlagRequired(protoRepositoryOwnerFlagName)
	}
	if *protoRepositoryRepo == "" {
		return nil, errorFlagRequired(protoRepositoryRepoFlagName)
	}
	if *protoRepositoryCommit == "" {
		return nil, errorFlagRequired(protoRepositoryCommitFlagName)
	}
	archive := &pppb.ProtoArchive{
		Repository: &pppb.ProtoRepository{
			Host:     *protoRepositoryHost,
			Owner:    *protoRepositoryOwner,
			Name:     *protoRepositoryRepo,
			FullName: fmt.Sprintf("%s/%s/%s", *protoRepositoryHost, *protoRepositoryOwner, *protoRepositoryRepo),
		},
		CommitSha1: *protoRepositoryCommit,
		Root:       *protoRepositoryRoot,
	}
	archive.ShortSha1 = archive.CommitSha1[0:7]

	if err := collectArchiveCommitDetails(archive); err != nil {
		return nil, err
	}

	return archive, nil
}

func writeProtoOutputFile(msg proto.Message, filename string) error {
	data, err := proto.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling generated data: %v", err)
	}
	if err := os.WriteFile(filename, data, os.ModePerm); err != nil {
		return fmt.Errorf("writing proto file: %w", err)
	}
	return nil
}

func readImageDigestFile(flag flagName, filename string) (string, error) {
	if filename == "" {
		return "", errorFlagRequired(flag)
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", flag, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func writeJsonOutputFile(msg proto.Message, filename string) error {
	marshaler := protojson.MarshalOptions{
		Multiline: true,
		Indent:    "  ",
	}
	jsonstr, err := marshaler.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling json: %w", err)
	}
	if err := os.WriteFile(filename, []byte(jsonstr), os.ModePerm); err != nil {
		return fmt.Errorf("writing json file: %w", err)
	}
	return nil
}

func makeProtoPlugin(
	archive *pppb.ProtoArchive,
	digest string,
) (*pppb.ProtoPlugin, error) {

	plugin := &pppb.ProtoPlugin{
		Archive:  archive,
		Name:     *protoPluginName,
		FullName: makeProtoPluginFullName(archive, *protoPluginName),
		Lang:     parseLanguage(*protoPluginLanguage),
		Image: &pppb.ProtoPlugin_ContainerImage{
			Registry:   *imageRegistry,
			Repository: *imageRepository,
			Sha256:     digest,
			Entrypoint: *imageEntrypoint,
		},
	}

	return plugin, nil
}

func makeProtoPluginFullName(archive *pppb.ProtoArchive, name string) string {
	root := archive.Root
	if root == "" {
		root = "~"
	}
	return path.Join(archive.Repository.FullName, archive.ShortSha1, archive.Root, name)
}

func errorFlagRequired(name flagName) error {
	return fmt.Errorf("flag required but not provided: -%s", name)
}

func collectArchiveCommitDetails(archive *pppb.ProtoArchive) error {
	ghc := createGithubClient()
	ctx := context.Background()
	commit, _, err := ghc.Git.GetCommit(ctx, archive.Repository.Owner, archive.Repository.Name, archive.CommitSha1)
	if err != nil {
		return fmt.Errorf("gathering git commit details: %v", err)
	}
	archive.CommitMessage = commit.GetMessage()
	archive.CommitAuthor = commit.Author.GetEmail()
	archive.CommitTime = timestamppb.New(commit.GetAuthor().GetDate())
	return nil
}

// Create new client.
func createGithubClient() *github.Client {
	username := os.Getenv("GITHUB_USER")
	password := os.Getenv("GITHUB_TOKEN")
	cacheDir := os.Getenv("GITHUB_CACHE_DIR")

	// Create a BasicAuthTransport if the user has these env var
	// configured
	var basicAuth *github.BasicAuthTransport
	if username != "" && password != "" {
		basicAuth = &github.BasicAuthTransport{
			Username: strings.TrimSpace(username),
			Password: strings.TrimSpace(password),
		}
	}

	// Create a cache/transport implementation
	var cacheTransport *httpcache.Transport
	cache := diskcache.New(cacheDir)
	cacheTransport = httpcache.NewTransport(cache)

	// Create a Client
	if basicAuth != nil {
		basicAuth.Transport = cacheTransport
		return github.NewClient(basicAuth.Client())
	}

	return github.NewClient(cacheTransport.Client())
}

// ListFiles - convenience debugging function to log the files under a given dir
func ListFiles(dir string) error {
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			log.Printf("%v\n", err)
			return err
		}
		if info.Mode()&os.ModeSymlink > 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			log.Printf("%s -> %s", path, link)
			return nil
		}

		log.Println(path)
		return nil
	})
}

func parseLanguage(lang string) pppb.ProtoPlugin_Lang {
	switch lang {
	case "":
		log.Fatal("-language must not be empty")
	case "c":
		return pppb.ProtoPlugin_LANG_C
	case "clojure":
		return pppb.ProtoPlugin_LANG_CLOJURE
	case "cpp":
		return pppb.ProtoPlugin_LANG_CPP
	case "c++":
		return pppb.ProtoPlugin_LANG_CPP
	case "csharp":
		return pppb.ProtoPlugin_LANG_CSHARP
	case "D":
		return pppb.ProtoPlugin_LANG_D
	case "haskell":
		return pppb.ProtoPlugin_LANG_HASKELL
	case "java":
		return pppb.ProtoPlugin_LANG_JAVA
	case "JS":
		return pppb.ProtoPlugin_LANG_JS
	case "julia":
		return pppb.ProtoPlugin_LANG_JULIA
	case "jvm":
		return pppb.ProtoPlugin_LANG_JVM
	case "kotlin":
		return pppb.ProtoPlugin_LANG_KOTLIN
	case "lua":
		return pppb.ProtoPlugin_LANG_LUA
	case "objc":
		return pppb.ProtoPlugin_LANG_OBJC
	case "other":
		return pppb.ProtoPlugin_LANG_OTHER
	case "perl":
		return pppb.ProtoPlugin_LANG_PERL
	case "php":
		return pppb.ProtoPlugin_LANG_PHP
	case "python":
		return pppb.ProtoPlugin_LANG_PYTHON
	case "R":
		return pppb.ProtoPlugin_LANG_R
	case "ruby":
		return pppb.ProtoPlugin_LANG_RUBY
	case "rust":
		return pppb.ProtoPlugin_LANG_RUST
	case "scala":
		return pppb.ProtoPlugin_LANG_SCALA
	case "starlark":
		return pppb.ProtoPlugin_LANG_STARLARK
	case "swift":
		return pppb.ProtoPlugin_LANG_SWIFT
	}
	return pppb.ProtoPlugin_LANG_UNDEFINED
}
