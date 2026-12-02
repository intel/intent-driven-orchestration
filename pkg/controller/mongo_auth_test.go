package controller

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestMongoRequiresAuthentication(t *testing.T) {
	t.Setenv("MONGO_URL", "")
	for _, uri := range []string{
		"mongodb://planner-mongodb-service:27017/", "mongodb://user@localhost/", "mongodb://user:@localhost/", "not-a-uri",
	} {
		if _, err := mongoClientOptions(uri); err == nil {
			t.Errorf("accepted credentialless URI")
		}
	}
	uri := "mongodb://ido:private-password@localhost/intents?authSource=intents&authMechanism=SCRAM-SHA-256"
	opts, err := mongoClientOptions(uri)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Auth.Username != "ido" || opts.Auth.AuthSource != "intents" {
		t.Fatal("authentication configuration lost")
	}
	t.Setenv("MONGO_URL", uri)
	opts, err = mongoClientOptions("mongodb://unused:27017/")
	if err != nil || opts.Auth == nil || opts.Auth.Username != "ido" {
		t.Fatal("Secret URI did not override ConfigMap endpoint")
	}
	t.Setenv("MONGO_URL", "mongodb://localhost/")
	if _, err := mongoClientOptions(uri); err == nil {
		t.Fatal("insecure Secret URI did not fail closed")
	}
}

// Run against an isolated, initialized MongoDB using IDO_TEST_MONGO_URI. Never
// point this at a production knowledge base: it creates and removes a test model.
func TestMongoAuthenticationIntegration(t *testing.T) {
	uri := os.Getenv("IDO_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set IDO_TEST_MONGO_URI for isolated MongoDB integration test")
	}
	t.Setenv("MONGO_URL", uri)
	tracer := NewMongoTracer("mongodb://ignored/")
	if tracer.client == nil {
		t.Fatal("authenticated knowledge-base connection failed")
	}
	defer func() {
		if err := tracer.client.Disconnect(context.Background()); err != nil {
			t.Errorf("disconnect authenticated client: %v", err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	modelName := fmt.Sprintf("psirt-regression-%d", time.Now().UnixNano())
	collection := tracer.client.Database("intents").Collection("effects")
	_, err := collection.InsertOne(ctx, bson.M{"name": modelName, "group": "test", "profileName": "test", "static": true, "data": bson.M{"value": 42}})
	if err != nil {
		t.Fatal("authenticated model write failed")
	}
	defer func() {
		if _, err := collection.DeleteMany(context.Background(), bson.M{"name": modelName}); err != nil {
			t.Errorf("remove integration test model: %v", err)
		}
	}()
	effect, err := tracer.GetEffect(modelName, "test", "test", 1, func() interface{} {
		return &struct {
			Value int `json:"value"`
		}{}
	})
	if err != nil || effect.(*struct {
		Value int `json:"value"`
	}).Value != 42 {
		t.Fatal("authenticated model read failed")
	}
	endpoint, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	endpoint.User = nil
	query := endpoint.Query()
	query.Del("authMechanism")
	endpoint.RawQuery = query.Encode()
	anonymous, err := mongo.Connect(ctx, options.Client().ApplyURI(endpoint.String()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := anonymous.Disconnect(context.Background()); err != nil {
			t.Errorf("disconnect anonymous client: %v", err)
		}
	}()
	for _, operation := range []func() error{
		func() error {
			_, err := anonymous.Database("intents").Collection("effects").InsertOne(ctx, bson.M{"name": modelName, "static": true})
			return err
		},
		func() error { return anonymous.Database("intents").Collection("events").FindOne(ctx, bson.M{}).Err() },
	} {
		err := operation()
		var commandError mongo.CommandError
		if !errors.As(err, &commandError) || commandError.Code != 13 {
			t.Fatalf("anonymous access was not rejected as unauthorized: %v", err)
		}
	}
	err = tracer.client.Database("admin").RunCommand(ctx, bson.D{{Key: "usersInfo", Value: 1}}).Err()
	var commandError mongo.CommandError
	if !errors.As(err, &commandError) || commandError.Code != 13 {
		t.Fatal("application user can access administrative user records")
	}
	endpoint.User = url.UserPassword("ido", "wrong-password")
	wrong, err := mongo.Connect(ctx, options.Client().ApplyURI(endpoint.String()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := wrong.Disconnect(context.Background()); err != nil {
			t.Errorf("disconnect incorrect-password client: %v", err)
		}
	}()
	if err := wrong.Ping(ctx, nil); err == nil {
		t.Fatal("incorrect password authenticated")
	}
}
