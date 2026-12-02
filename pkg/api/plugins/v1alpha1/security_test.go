package plugins

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"math"
	"net"
	"os"
	"testing"
	"time"

	"github.com/intel/intent-driven-orchestration/internal/testutil"
	protobufs "github.com/intel/intent-driven-orchestration/pkg/api/plugins/v1alpha1/protobufs"
	"github.com/intel/intent-driven-orchestration/pkg/planner/actuators"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestRegistrationRequiresTokenBeforeParsing(t *testing.T) {
	pm := NewPluginManagerServer(nil, "localhost", 0)
	pm.authToken = "private-test-token"
	for _, token := range []string{"", "wrong"} {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(pluginAuthMetadataKey, token))
		if _, err := pm.Register(ctx, nil); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("unauthorized registration: %v", err)
		}
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(pluginAuthMetadataKey, pm.authToken))
	if _, err := pm.Register(ctx, nil); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if len(pm.registeredPlugins) != 0 {
		t.Fatal("unauthorized registration changed registry")
	}
	// No token can authenticate against an unconfigured server.
	if err := requirePluginAuth(metadata.NewIncomingContext(context.Background(), metadata.Pairs(pluginAuthMetadataKey, "")), ""); status.Code(err) != codes.Unauthenticated {
		t.Fatal("empty token accepted")
	}
}

func TestPluginRejectsMissingTLSAndSampleToken(t *testing.T) {
	t.Setenv(pluginAuthTokenEnvVar, "change-me-to-a-long-random-secret")
	if _, err := getPluginAuthToken(); err == nil {
		t.Fatal("sample token accepted")
	}
	t.Setenv(pluginAuthTokenEnvVar, "private-test-token")
	t.Setenv("IDO_PLUGIN_TLS_CERT", "")
	t.Setenv("IDO_PLUGIN_TLS_KEY", "")
	if err := NewPluginManagerServer(nil, "localhost", 0).Start(); err == nil {
		t.Fatal("manager started without TLS")
	}
	if err := NewActuatorPluginStub("test", "localhost", 0, "localhost", 0).Start(); err == nil {
		t.Fatal("plugin started without TLS")
	}
}

func TestPluginMutualTLSAndCallbackAuthentication(t *testing.T) {
	testutil.ConfigurePluginTLS(t)
	serverCreds, err := pluginTLSCredentials()
	if err != nil {
		t.Fatal(err)
	}
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer(grpc.Creds(serverCreds))
	stub := NewActuatorPluginStub("test", "localhost", 0, "localhost", 0)
	stub.authToken = "private-test-token"
	protobufs.RegisterActuatorPluginServer(server, stub)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	dial := func(creds credentials.TransportCredentials) *grpc.ClientConn {
		t.Helper()
		conn, err := grpc.NewClient("passthrough:///localhost", grpc.WithTransportCredentials(creds), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	client := protobufs.NewActuatorPluginClient(dial(serverCreds.Clone()))
	for _, token := range []string{"", "wrong"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		ctx = metadata.AppendToOutgoingContext(ctx, pluginAuthMetadataKey, token)
		if _, err := client.Perform(ctx, &protobufs.PerformRequest{}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("Perform accepted missing/wrong token: %v", err)
		}
		if _, err := client.Effect(ctx, &protobufs.EffectRequest{}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("Effect accepted missing/wrong token: %v", err)
		}
		stream, err := client.NextState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("NextState accepted missing/wrong token: %v", err)
		}
		cancel()
	}
	// These connections have the correct token, but lack a trusted peer identity.
	pem, err := os.ReadFile(os.Getenv("IDO_PLUGIN_TLS_CA"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	for _, creds := range []credentials.TransportCredentials{
		insecure.NewCredentials(),
		credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}),
		credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}),
	} {
		denied := protobufs.NewActuatorPluginClient(dial(creds))
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		ctx = metadata.AppendToOutgoingContext(ctx, pluginAuthMetadataKey, stub.authToken)
		if _, err := denied.Perform(ctx, &protobufs.PerformRequest{}); err == nil {
			t.Fatal("untrusted transport accepted")
		}
		cancel()
	}
}

func TestMalformedPluginResponsesAreRejected(t *testing.T) {
	good := func() *protobufs.NextStateResponse {
		return &protobufs.NextStateResponse{
			States: []*protobufs.State{{Intent: &protobufs.Intent{}}}, Utilities: []float64{1},
			Actions: []*protobufs.Action{{Name: "owner", Properties: &protobufs.ActionProperties{Type: protobufs.PropertyType_INT_PROPERTY}}},
		}
	}
	cases := []func(*protobufs.NextStateResponse){
		func(r *protobufs.NextStateResponse) { r.Utilities = nil },
		func(r *protobufs.NextStateResponse) { r.Utilities = append(r.Utilities, 2) },
		func(r *protobufs.NextStateResponse) { r.States[0] = nil },
		func(r *protobufs.NextStateResponse) { r.States[0].Intent = nil },
		func(r *protobufs.NextStateResponse) { r.Actions[0] = nil },
		func(r *protobufs.NextStateResponse) { r.Actions[0].Properties = nil },
		func(r *protobufs.NextStateResponse) { r.Actions[0].Name = "rmPod" },
		func(r *protobufs.NextStateResponse) { r.Utilities[0] = math.NaN() },
		func(r *protobufs.NextStateResponse) { r.Utilities[0] = math.Inf(1) },
		func(r *protobufs.NextStateResponse) {
			r.States[0].CurrentPods = map[string]*protobufs.PodState{"pod": nil}
		},
	}
	for i, mutate := range cases {
		response := good()
		mutate(response)
		states, utilities, actions := getNextStateResponse(response, "owner")
		if len(states)+len(utilities)+len(actions) != 0 {
			t.Fatalf("malformed response %d accepted", i)
		}
	}
	response := good()
	response.States = append(response.States, &protobufs.State{Intent: &protobufs.Intent{Key: "second"}})
	response.Utilities = []float64{7, 9}
	response.Actions = append([]*protobufs.Action{{Name: "rmPod"}}, response.Actions...)
	states, utilities, actions := getNextStateResponse(response, "owner")
	if len(states) != 1 || len(utilities) != 1 || len(actions) != 1 || states[0].Intent.Key != "second" || utilities[0] != 9 {
		t.Fatal("filtered tuples lost alignment")
	}
}

// Only Name is needed: registration must reject this alias before calling any
// actuator method or opening the attacker-selected callback endpoint.
type namedActuator struct{ actuators.Actuator }

func (namedActuator) Name() string { return "rmPod" }
func TestRegistrationCannotShadowBuiltInActuator(t *testing.T) {
	pm := NewPluginManagerServer([]actuators.Actuator{namedActuator{}}, "localhost", 0)
	pm.authToken = "private-test-token"
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(pluginAuthMetadataKey, pm.authToken))
	request := &protobufs.RegisterRequest{PInfo: &protobufs.PluginInfo{Name: "rmPod", Endpoint: "localhost:9", SupportedVersions: pluginVersion}}
	if _, err := pm.Register(ctx, request); status.Code(err) != codes.AlreadyExists {
		t.Fatal("built-in name was not reserved")
	}
	if len(pm.registeredPlugins) != 0 {
		t.Fatal("built-in actuator was shadowed")
	}
}
