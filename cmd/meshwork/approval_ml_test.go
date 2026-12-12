//go:build go1.27

package main

import "testing"

func TestMLDSAReview(t *testing.T) { checkApproval(t, "ml-dsa-65") }
