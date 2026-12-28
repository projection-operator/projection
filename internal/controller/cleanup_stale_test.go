/*
Copyright 2026 The projection Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	projectionv1 "github.com/projection-operator/projection/api/v1"
)

func TestCleanupStaleDestinations_PrunesRenamedDestination(t *testing.T) {
	ctx := context.Background()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}

	proj := &projectionv1.Projection{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-proj",
			Namespace: "app",
			UID:       types.UID("uid-proj-1"),
		},
		Spec: projectionv1.ProjectionSpec{
			Source: projectionv1.SourceRef{
				Kind:      "ConfigMap",
				Version:   "v1",
				Namespace: "app",
				Name:      "src",
			},
			Destination: projectionv1.ProjectionDestination{
				Name: "new-dst",
			},
		},
	}

	mkCM := func(name string, labels, annotations map[string]string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("v1")
		u.SetKind("ConfigMap")
		u.SetNamespace("app")
		u.SetName(name)
		u.SetLabels(labels)
		u.SetAnnotations(annotations)
		return u
	}

	ownedLabels := map[string]string{ownedByUIDLabel: string(proj.UID)}
	ownedAnn := map[string]string{ownedByAnnotation: ownerKey(proj)}

	oldOwned := mkCM("old-dst", ownedLabels, ownedAnn)
	newOwned := mkCM("new-dst", ownedLabels, ownedAnn)
	stranger := mkCM("stranger-dst", ownedLabels, map[string]string{ownedByAnnotation: "other/proj"})

	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{cmGVR: "ConfigMapList"},
		oldOwned, newOwned, stranger,
	)

	deps := &ControllerDeps{DynamicClient: dyn}
	if err := deps.cleanupStaleDestinations(ctx, proj, cmGVR); err != nil {
		t.Fatalf("cleanupStaleDestinations returned error: %v", err)
	}

	if _, err := dyn.Resource(cmGVR).Namespace("app").Get(ctx, "old-dst", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected old-dst to be deleted, got err=%v", err)
	}
	if _, err := dyn.Resource(cmGVR).Namespace("app").Get(ctx, "new-dst", metav1.GetOptions{}); err != nil {
		t.Fatalf("expected new-dst to remain, got err=%v", err)
	}
	if _, err := dyn.Resource(cmGVR).Namespace("app").Get(ctx, "stranger-dst", metav1.GetOptions{}); err != nil {
		t.Fatalf("expected stranger-dst (mismatched annotation) to remain, got err=%v", err)
	}
}

func TestCleanupStaleClusterDestinations_PrunesRenamedDestination(t *testing.T) {
	ctx := context.Background()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}

	cp := &projectionv1.ClusterProjection{
		ObjectMeta: metav1.ObjectMeta{
			Name: "cluster-proj",
			UID:  types.UID("uid-cp-1"),
		},
		Spec: projectionv1.ClusterProjectionSpec{
			Source: projectionv1.SourceRef{
				Kind:      "ConfigMap",
				Version:   "v1",
				Namespace: "src-ns",
				Name:      "src",
			},
			Destination: projectionv1.ClusterProjectionDestination{
				Name:       "new-dst",
				Namespaces: []string{"ns-a"},
			},
		},
	}

	mkCM := func(ns, name string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("v1")
		u.SetKind("ConfigMap")
		u.SetNamespace(ns)
		u.SetName(name)
		u.SetLabels(map[string]string{ownedByClusterUIDLabel: string(cp.UID)})
		u.SetAnnotations(map[string]string{ownedByClusterAnnotation: clusterOwnerKey(cp)})
		return u
	}

	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		scheme,
		map[schema.GroupVersionResource]string{cmGVR: "ConfigMapList"},
		mkCM("ns-a", "old-dst"),
		mkCM("ns-a", "new-dst"),
		mkCM("ns-b", "new-dst"),
	)

	deps := &ControllerDeps{DynamicClient: dyn}
	if err := deps.cleanupStaleClusterDestinations(ctx, cp, cmGVR, []string{"ns-a"}); err != nil {
		t.Fatalf("cleanupStaleClusterDestinations returned error: %v", err)
	}

	if _, err := dyn.Resource(cmGVR).Namespace("ns-a").Get(ctx, "old-dst", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected ns-a/old-dst to be deleted, got err=%v", err)
	}
	if _, err := dyn.Resource(cmGVR).Namespace("ns-b").Get(ctx, "new-dst", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected deselected ns-b/new-dst to be deleted, got err=%v", err)
	}
	if _, err := dyn.Resource(cmGVR).Namespace("ns-a").Get(ctx, "new-dst", metav1.GetOptions{}); err != nil {
		t.Fatalf("expected retained ns-a/new-dst to remain, got err=%v", err)
	}
}
