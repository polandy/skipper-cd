// Build sections inherited through extends:, which compose merges into the service before it builds.

package deploy

import (
	"log/slog"
	"path/filepath"
	"strings"
)

// inheritBuilds gives each service of the file at path the build: it takes over through extends:.
func (cf *composeFile) inheritBuilds(path string) {
	resolver := extendsResolver{files: map[string]*composeFile{path: cf}}
	resolved := make(map[string]inheritedBuild)
	for name, svc := range cf.Services {
		if svc.Extends != nil {
			resolved[name] = resolver.resolve(path, name, map[extendedService]bool{})
		}
	}
	// Applied after the walk, which reads the services as written.
	for name, got := range resolved {
		svc := cf.Services[name]
		svc.Build = got.build
		cf.Services[name] = svc
		if got.build != nil && svc.Image == "" && got.image != "" {
			cf.inheritedImages = append(cf.inheritedImages, got.image)
		}
	}
	cf.unresolvedExtends = resolver.unresolved
}

// extendedService is one step of an extends: chain.
type extendedService struct{ path, name string }

// inheritedBuild is what a service takes over: a build context from another file is relative to the asking file.
type inheritedBuild struct {
	build any
	image string
}

type extendsResolver struct {
	files      map[string]*composeFile
	unresolved bool
}

// resolve returns the build and image of a service; a missing file or service, or a cycle, adds nothing and is left to compose to report.
func (r *extendsResolver) resolve(path, name string, seen map[extendedService]bool) inheritedBuild {
	step := extendedService{path, name}
	cf := r.file(path)
	if seen[step] || cf == nil {
		return inheritedBuild{}
	}
	seen[step] = true
	svc, ok := cf.Services[name]
	if !ok {
		return inheritedBuild{}
	}
	own := inheritedBuild{build: svc.Build, image: svc.Image}

	file, service := extendsTarget(svc.Extends)
	if service == "" {
		return own
	}
	if strings.Contains(file+service, "$") {
		r.unresolved = true
		return own
	}
	target := path
	if file != "" {
		target = file
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
	}
	base := r.resolve(target, service, seen)
	if own.image == "" {
		own.image = base.image
	}
	if base.build == nil || svc.ReplacesBuild {
		return own
	}
	if target != path {
		base.build = rebaseBuild(base.build, filepath.Dir(path), filepath.Dir(target))
	}
	if own.build == nil {
		own.build = base.build
	} else {
		own.build = mergeBuild(base.build, own.build)
	}
	return own
}

// file parses each referenced file once; nil when it does not parse.
func (r *extendsResolver) file(path string) *composeFile {
	cf, ok := r.files[path]
	if !ok {
		var err error
		if cf, err = parseDeclaredComposeFile(path); err != nil {
			slog.Debug("extended compose file does not parse, its builds are not tracked", "path", path, "err", err)
		}
		r.files[path] = cf
	}
	return cf
}

// extendsTarget reads both forms of extends:; an empty file is the same file.
func extendsTarget(extends any) (file, service string) {
	switch v := extends.(type) {
	case string:
		return "", v
	case map[string]any:
		file, _ = v["file"].(string)
		service, _ = v["service"].(string)
	}
	return file, service
}

// rebaseBuild rewrites a relative context of a build: from dir to be relative to the dir to; it stays relative, so it is pinned like any other (ADR-0057).
func rebaseBuild(build any, to, dir string) any {
	merged := mergeBuild(build, nil)
	context, _ := merged["context"].(string)
	if filepath.IsAbs(context) || isRemoteOrInterpolatedContext(context) {
		return merged
	}
	rel, err := filepath.Rel(to, dir)
	if err != nil {
		rel = dir
	}
	merged["context"] = filepath.Join(rel, context)
	return merged
}
