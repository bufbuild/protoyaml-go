// Copyright 2023-2026 Buf Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package protoyaml

import (
	"strings"
	"testing"
	"time"

	testv1 "buf.build/go/protoyaml/internal/gen/proto/buf/protoyaml/test/v1"
	"buf.build/go/protoyaml/internal/gen/proto/bufext/cel/expr/conformance/proto3"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type testCustomUnmarshaler struct{}

var _ CustomUnmarshaler = (*testCustomUnmarshaler)(nil)

func (t *testCustomUnmarshaler) Unmarshal(node *yaml.Node, msg proto.Message) (bool, error) {
	if node.Kind != yaml.ScalarNode {
		return false, nil
	}
	protoTs, ok := msg.(*timestamppb.Timestamp)
	if !ok {
		return false, nil
	}

	switch strings.ToLower(node.Value) {
	case "epoch":
		proto.Reset(protoTs)
		return true, nil
	case "today":
		proto.Merge(protoTs, timestamppb.Now())
		return true, nil
	case "tomorrow":
		proto.Merge(protoTs, timestamppb.New(time.Now().Add(24*time.Hour)))
		return true, nil
	case "yesterday":
		proto.Merge(protoTs, timestamppb.New(time.Now().Add(-24*time.Hour)))
		return true, nil
	}
	return false, nil
}

func TestCustomUnmarshal(t *testing.T) {
	t.Parallel()
	options := UnmarshalOptions{
		CustomUnmarshaler: &testCustomUnmarshaler{},
	}
	for _, testCase := range []struct {
		Input string
		Time  time.Time
	}{
		{Input: "epoch", Time: time.UnixMicro(0)},
		{Input: "today", Time: time.Now()},
		{Input: "tomorrow", Time: time.Now().Add(24 * time.Hour)},
		{Input: "yesterday", Time: time.Now().Add(-24 * time.Hour)},
		{Input: "2023-10-01T00:00:00Z", Time: time.Date(2023, 10, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(testCase.Input, func(t *testing.T) {
			t.Parallel()
			actual := &timestamppb.Timestamp{}
			err := options.Unmarshal([]byte(testCase.Input), actual)
			require.NoError(t, err)
			delta := actual.AsTime().Sub(testCase.Time)
			assert.LessOrEqual(t, delta, 1*time.Hour)
		})
	}
}

func TestParseDuration(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		Input    string
		Expected *durationpb.Duration
		ErrMsg   string
	}{
		{Input: "", Expected: nil, ErrMsg: "invalid duration"},
		{Input: "-", Expected: nil, ErrMsg: "invalid duration"},
		{Input: "s", Expected: nil, ErrMsg: "invalid number"},
		{Input: ".", Expected: nil, ErrMsg: "invalid number"},
		{Input: "-s", Expected: nil, ErrMsg: "invalid number"},
		{Input: ".s", Expected: nil, ErrMsg: "invalid number"},
		{Input: "-.", Expected: nil, ErrMsg: "invalid number"},
		{Input: "-.s", Expected: nil, ErrMsg: "invalid number"},
		{Input: "--0s", Expected: nil, ErrMsg: "invalid number"},
		{Input: "0y", Expected: nil, ErrMsg: "unknown unit"},
		{Input: "0so", Expected: nil, ErrMsg: "unknown unit"},
		{Input: "0os", Expected: nil, ErrMsg: "unknown unit"},
		{Input: "0s-0ms", Expected: nil, ErrMsg: "invalid number"},
		{Input: "0.5ns", Expected: nil, ErrMsg: "fractional nanos"},
		{Input: "0.0005us", Expected: nil, ErrMsg: "fractional nanos"},
		{Input: "0.0000005μs", Expected: nil, ErrMsg: "fractional nanos"},
		{Input: "0.0000000005ms", Expected: nil, ErrMsg: "fractional nanos"},
		{Input: "9223372036854775807s", Expected: &durationpb.Duration{Seconds: 9223372036854775807}},
		{Input: "9223372036854775808s", ErrMsg: "out of range"},
		{Input: "-9223372036854775808s", Expected: &durationpb.Duration{Seconds: -9223372036854775808}},
		{Input: "-9223372036854775809s", ErrMsg: "out of range"},
		{Input: "18446744073709551615s", ErrMsg: "out of range"},
		{Input: "18446744073709551616s", ErrMsg: "overflow"},
		{Input: "0"},
		{Input: "0s"},
		{Input: "-0s"},
		{Input: "1s", Expected: &durationpb.Duration{Seconds: 1}},
		{Input: "-1s", Expected: &durationpb.Duration{Seconds: -1}},
		{Input: "1.5s", Expected: &durationpb.Duration{Seconds: 1, Nanos: 500000000}},
		{Input: "-1.5s", Expected: &durationpb.Duration{Seconds: -1, Nanos: -500000000}},
		{Input: "1.000000001s", Expected: &durationpb.Duration{Seconds: 1, Nanos: 1}},
		{Input: "1.0000000001s", ErrMsg: "fractional nanos"},
		{Input: "1.000000000s", Expected: &durationpb.Duration{Seconds: 1}},
		{Input: "1.0000000010s", Expected: &durationpb.Duration{Seconds: 1, Nanos: 1}},
		{Input: "1h", Expected: &durationpb.Duration{Seconds: 3600}},
		{Input: "1m", Expected: &durationpb.Duration{Seconds: 60}},
		{Input: "1h1m", Expected: &durationpb.Duration{Seconds: 3660}},
		{Input: "1h1m1s", Expected: &durationpb.Duration{Seconds: 3661}},
		{Input: "1h1m1.5s", Expected: &durationpb.Duration{Seconds: 3661, Nanos: 500000000}},
		{Input: "1.5h1m1.5s", Expected: &durationpb.Duration{Seconds: 5461, Nanos: 500000000}},
		{Input: "1.5h1m1.5s1.5h1m1.5s", Expected: &durationpb.Duration{Seconds: 10923}},
		{Input: "1h1m1s1ms1us1μs1µs1ns", Expected: &durationpb.Duration{Seconds: 3661, Nanos: 1003001}},
	} {
		t.Run(testCase.Input, func(t *testing.T) {
			t.Parallel()
			actual, err := ParseDuration(testCase.Input)
			if testCase.ErrMsg != "" {
				require.ErrorContains(t, err, testCase.ErrMsg)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.Expected.GetSeconds(), actual.GetSeconds())
			assert.Equal(t, testCase.Expected.GetNanos(), actual.GetNanos())
		})
	}
}

func TestExtension(t *testing.T) {
	t.Parallel()

	actual := &testv1.Proto2Test{}
	err := Unmarshal([]byte(`[buf.protoyaml.test.v1.p2t_string_ext]: hi`), actual)
	require.NoError(t, err)
	require.Equal(t, "hi", proto.GetExtension(actual, testv1.E_P2TStringExt))
}

func TestUnmarshalErrorWithYAMLLineBreaks(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		sep  string
	}{
		{name: "cr", sep: "\r"},
		{name: "crlf", sep: "\r\n"},
		{name: "nel", sep: "\u0085"},
		{name: "line_separator", sep: "\u2028"},
		{name: "paragraph_separator", sep: "\u2029"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			input := []byte("name: \"foobar\"" + testCase.sep + "unknown_field: 2" + testCase.sep)
			actual := &testv1.EditionsTest{}
			err := UnmarshalOptions{Path: "test.yaml"}.Unmarshal(input, actual)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "test.yaml:2:1")
			assert.Contains(t, err.Error(), "unknown_field: 2\n")
			assert.NotContains(t, err.Error(), "\r")
		})
	}
}

func TestEditions(t *testing.T) {
	t.Parallel()

	expected := &testv1.EditionsTest{
		Name: new("foobar"),
		Nested: &testv1.EditionsTest_Nested{
			Ids: []int64{0, 1, 1, 2, 3, 5, 8},
		},
		Enum: testv1.OpenEnum_OPEN_ENUM_UNSPECIFIED,
	}
	actual := &testv1.EditionsTest{}
	data := []byte(`
name: "foobar"
enum: OPEN_ENUM_UNSPECIFIED
nested:
  ids: [0, 1, 1, 2, 3, 5, 8]`)
	err := Unmarshal(data, actual)
	require.NoError(t, err)
	require.Empty(t, cmp.Diff(expected, actual, protocmp.Transform()))
}

func TestRequiredFields(t *testing.T) {
	t.Parallel()

	actual := &testv1.EditionsTest{}
	err := Unmarshal([]byte(`enum: OPEN_ENUM_UNSPECIFIED`), actual)
	require.ErrorContains(t, err, "required field buf.protoyaml.test.v1.EditionsTest.name not set")

	err = UnmarshalOptions{AllowPartial: true}.Unmarshal([]byte(`enum: OPEN_ENUM_UNSPECIFIED`), actual)
	require.NoError(t, err)
	expected := &testv1.EditionsTest{
		Enum: testv1.OpenEnum_OPEN_ENUM_UNSPECIFIED,
	}
	require.Empty(t, cmp.Diff(expected, actual, protocmp.Transform()))
}

func TestDiscardUnknown(t *testing.T) {
	t.Parallel()

	data := []byte(`
unknown: hi
values:
  - oneof_string_value: hi
`)

	actual := &testv1.Proto2Test{}
	err := Unmarshal(data, actual)
	require.Error(t, err)

	err = UnmarshalOptions{
		DiscardUnknown: true,
	}.Unmarshal(data, actual)
	require.NoError(t, err)
	require.Equal(t, "hi", actual.GetValues()[0].GetOneofStringValue())
}

func TestUnmarshalDocuments(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"", "# comment\n", "---\n{}\n...\n# comment\n"} {
		require.NoError(t, Unmarshal([]byte(input), &proto3.TestAllTypes{}))
	}
	for _, second := range []string{"single_string: x", "", "null"} {
		input := []byte("single_int32: 1\n---\n" + second)
		err := UnmarshalOptions{Path: "test.yaml"}.Unmarshal(input, &proto3.TestAllTypes{})
		assert.ErrorContains(t, err, "test.yaml:2:1 unexpected second YAML document")
	}
	require.Error(t, Unmarshal([]byte("{}\n---\n["), &proto3.TestAllTypes{}))
	require.ErrorContains(t, Unmarshal(nil, &testv1.EditionsTest{}), "required field")
}

func TestUnmarshalDuplicateKeys(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		input string
		want  string
	}{
		{"single_int32: 1\nsingle_int32: 2", `test.yaml:2:1 duplicate field "single_int32"`},
		{"single_int32: 0\nsingleInt32: 2", `duplicate field "singleInt32"`},
		{"singleInt32: 1\n1: 2", `duplicate field "1"`},
		{"single_timestamp: null\nsingleTimestamp: null", `duplicate field "singleTimestamp"`},
		{"repeated_int32: []\nrepeated_int32: [1]", `duplicate field "repeated_int32"`},
		{"standalone_message: {bb: 1, bb: 2}", `duplicate field "bb"`},
		{"map_int32_string: {1: a, 0x1: b}", `duplicate map key "0x1"`},
		{"single_value: [{k: 1, k: 2}]", `duplicate map key "k"`},
		{`single_any: {"@type": google.protobuf.Value, "@type": google.protobuf.Value, value: 1}`, `duplicate field "@type"`},
		{`single_any: {"@type": google.protobuf.Value, value: 1, value: 2}`, `duplicate field "value"`},
	} {
		t.Run(testCase.input, func(t *testing.T) {
			t.Parallel()
			for _, discard := range []bool{false, true} {
				options := UnmarshalOptions{Path: "test.yaml", DiscardUnknown: discard}
				err := options.Unmarshal([]byte(testCase.input), &proto3.TestAllTypes{})
				require.ErrorContains(t, err, testCase.want)
			}
		})
	}
}

func TestUnmarshalKeyScope(t *testing.T) {
	t.Parallel()
	input := []byte(`---
unknown: 1
unknown: 2
values:
  - single_int32: 1
    single_string: "---"
    repeated_int32: [1, 1]
    map_int32_string: {1: new, 2: other}
  - singleInt32: 2
...
# trailing comment
`)
	actual := &testv1.Proto3Test{}
	require.ErrorContains(t, Unmarshal(input, actual), "unknown field")
	actual = &testv1.Proto3Test{}
	require.NoError(t, UnmarshalOptions{DiscardUnknown: true}.Unmarshal(input, actual))
	require.Len(t, actual.GetValues(), 2)
	first := actual.GetValues()[0]
	assert.Equal(t, int32(1), first.GetSingleInt32())
	assert.Equal(t, "---", first.GetSingleString())
	assert.Equal(t, []int32{1, 1}, first.GetRepeatedInt32())
	assert.Equal(t, int32(2), actual.GetValues()[1].GetSingleInt32())
	require.NoError(t, Unmarshal([]byte("map_int32_string: {1: updated}"), first))
	assert.Equal(t, map[int32]string{1: "updated", 2: "other"}, first.GetMapInt32String())
}

func TestUnmarshalInvalidMapKeyAndValue(t *testing.T) {
	t.Parallel()
	actual := &proto3.TestAllTypes{MapBoolBool: map[bool]bool{false: true}}
	err := UnmarshalOptions{Path: "test.yaml"}.Unmarshal([]byte("map_bool_bool: {x: y}"), actual)
	require.ErrorContains(t, err, `test.yaml:1:17 expected bool, got "x"`)
	require.ErrorContains(t, err, `test.yaml:1:20 expected bool, got "y"`)
	assert.Equal(t, map[bool]bool{false: true}, actual.GetMapBoolBool())
}
