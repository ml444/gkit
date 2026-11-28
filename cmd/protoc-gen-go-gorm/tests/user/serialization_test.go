package user

import (
	"database/sql/driver"
	"github.com/ml444/gkit/dbx"
	"google.golang.org/protobuf/proto"
	"testing"
)

var _ driver.Valuer = (*UserInfo)(nil)
var _ driver.Valuer = (*User_DetailBlob)(nil)
var _ dbx.ITable = (*User)(nil)
var _ dbx.ITable = TUser{}
var _ dbx.ITModel = (*TUser)(nil)
var _ driver.Valuer = UserInfo_GroupIds(nil)

func TestMessageDatabaseArguments(t *testing.T) {
	message := &UserInfo{LoginCount: 7}
	value, err := driver.DefaultParameterConverter.ConvertValue(message)
	if err != nil {
		t.Fatal(err)
	}
	var restored UserInfo
	if err = restored.Scan(value); err != nil || !proto.Equal(message, &restored) {
		t.Fatalf("database argument round trip: %v", err)
	}
	var absent *UserInfo
	if value, err = driver.DefaultParameterConverter.ConvertValue(absent); err != nil || value != nil {
		t.Fatalf("nil database argument: %v %v", value, err)
	}
}

func TestMessageSerializationUsesPointers(t *testing.T) {
	source := &UserInfo{LoginCount: 7, GroupIds: []uint64{1, 2}}
	value, err := source.Value()
	if err != nil {
		t.Fatal(err)
	}
	var restored UserInfo
	if err = restored.Scan(value); err != nil || !proto.Equal(source, &restored) {
		t.Fatalf("JSON round trip: %v", err)
	}
	blob := &User_DetailBlob{LoginCount: 9, GroupIds: []int64{-1, 2}}
	value, err = blob.Value()
	if err != nil {
		t.Fatal(err)
	}
	var restoredBlob User_DetailBlob
	if err = restoredBlob.Scan(value); err != nil || !proto.Equal(blob, &restoredBlob) {
		t.Fatalf("blob round trip: %v", err)
	}
	var absent *UserInfo
	if value, err = absent.Value(); err != nil || value != nil {
		t.Fatalf("nil Value: %v %v", value, err)
	}
	if (&User{}).TableName() != "my_user" || (TUser{}).TableName() != "my_user" {
		t.Fatal("table name changed")
	}
}
