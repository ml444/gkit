package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/ml444/gkit/cmd/protoc-gen-go-gorm/orm"
)

// Compile the generated files against the real dbx and protobuf packages. Each
// case gets its own Go package so unrelated serializers cannot mask missing
// imports or helpers. Plain source structs suffice for the scalar fields here.
func TestGeneratedHelpersCompile(t *testing.T) {
	root := t.TempDir()
	moduleDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join("tests", "user", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	manifest = []byte(strings.NewReplacer(
		"=> ../../../../", "=> "+fmt.Sprintf("%q", filepath.Clean(filepath.Join(moduleDir, "..", ".."))),
		"=> ../../", "=> "+fmt.Sprintf("%q", moduleDir),
	).Replace(string(manifest)))
	writeGeneratedTestFile(t, filepath.Join(root, "go.mod"), manifest)
	sums, err := os.ReadFile(filepath.Join("tests", "user", "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	writeGeneratedTestFile(t, filepath.Join(root, "go.sum"), sums)

	newFile := func(path, model string, fields ...*descriptorpb.FieldDescriptorProto) *descriptorpb.FileDescriptorProto {
		options := &descriptorpb.MessageOptions{}
		proto.SetExtension(options, orm.E_Enable, true)
		return &descriptorpb.FileDescriptorProto{
			Name:    proto.String(path),
			Package: proto.String("models"),
			Syntax:  proto.String("proto3"),
			Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.com/models;models")},
			MessageType: []*descriptorpb.DescriptorProto{{
				Name: proto.String(model), Options: options, Field: fields,
			}},
		}
	}
	newField := func(name, typ string, number int32, kind descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
		options := &descriptorpb.FieldOptions{}
		proto.SetExtension(options, orm.E_Tags, &orm.ORMTags{Type: proto.String(typ)})
		return &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), Number: proto.Int32(number),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:  kind.Enum(), Options: options,
		}
	}
	bytesField := func(typ string) *descriptorpb.FieldDescriptorProto {
		return newField("data", typ, 1, descriptorpb.FieldDescriptorProto_TYPE_BYTES)
	}
	dateFields := func() []*descriptorpb.FieldDescriptorProto {
		return []*descriptorpb.FieldDescriptorProto{
			bytesField("blob"),
			newField("date", "date", 2, descriptorpb.FieldDescriptorProto_TYPE_UINT32),
			newField("time", "time", 3, descriptorpb.FieldDescriptorProto_TYPE_UINT32),
			newField("datetime", "datetime", 4, descriptorpb.FieldDescriptorProto_TYPE_UINT32),
		}
	}
	files := []*descriptorpb.FileDescriptorProto{
		newFile("first/model.proto", "First", dateFields()...),
		newFile("second/model.proto", "Second", dateFields()...),
	}
	for _, tc := range []struct {
		name     string
		files    []*descriptorpb.FileDescriptorProto
		source   string
		separate bool
	}{
		{"multi", files, "type First struct { Data []byte; Date, Time, Datetime uint32 }; type Second struct { Data []byte; Date, Time, Datetime uint32 }", false},
		{"multi_separate", files, "type First struct { Data []byte; Date, Time, Datetime uint32 }; type Second struct { Data []byte; Date, Time, Datetime uint32 }", true},
		{"blob", []*descriptorpb.FileDescriptorProto{newFile("blob.proto", "Blob", bytesField("blob"))}, "type Blob struct { Data []byte }", false},
		{"implicit", []*descriptorpb.FileDescriptorProto{newFile("implicit.proto", "Implicit", bytesField(""))}, "type Implicit struct { Data []byte }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(root, tc.name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeGeneratedTestFile(t, filepath.Join(dir, "models.go"), []byte("package models\n"+tc.source))
			generate := func(files []*descriptorpb.FileDescriptorProto) {
				request := &pluginpb.CodeGeneratorRequest{ProtoFile: files, Parameter: proto.String("paths=source_relative")}
				for _, file := range files {
					request.FileToGenerate = append(request.FileToGenerate, file.GetName())
				}
				gen, err := (protogen.Options{}).New(request)
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range gen.Files {
					generateFile(gen, file, nil)
				}
				response := gen.Response()
				if response.GetError() != "" {
					t.Fatal(response.GetError())
				}
				for _, file := range response.File {
					// Flatten the paths into a single package, including inputs
					// with identical basenames in different proto directories.
					name := strings.ReplaceAll(file.GetName(), "/", "_")
					writeGeneratedTestFile(t, filepath.Join(dir, name), []byte(file.GetContent()))
				}
			}
			if tc.separate {
				for _, file := range tc.files {
					generate([]*descriptorpb.FileDescriptorProto{file})
				}
			} else {
				generate(tc.files)
			}
			if tc.name == "blob" || tc.name == "implicit" {
				model := tc.files[0].MessageType[0].GetName()
				writeGeneratedTestFile(t, filepath.Join(dir, "roundtrip_test.go"), []byte(fmt.Sprintf(`package models

import (
	"bytes"
	"testing"
)

func TestBytesRoundTrip(t *testing.T) {
	source := []byte{0, 1, 127, 255}
	value, err := %[1]s_Data(source).Value()
	if err != nil { t.Fatal(err) }
	var restored %[1]s_Data
	if err := restored.Scan(value); err != nil { t.Fatal(err) }
	if !bytes.Equal(restored, source) { t.Fatal("bytes changed during serialization") }
	original := &%[1]s{Data: source}
	roundtrip := original.ToORM().ToSource().(*%[1]s)
	if !bytes.Equal(roundtrip.Data, source) { t.Fatal("bytes changed during model conversion") }
}
`, model)))
			}
		})
	}
	cmd := exec.Command("go", "test", "-mod=readonly", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile generated packages: %v\n%s", err, out)
	}
}

func writeGeneratedTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
