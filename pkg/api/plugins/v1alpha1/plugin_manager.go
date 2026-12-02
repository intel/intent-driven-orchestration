package plugins

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	protobufs "github.com/intel/intent-driven-orchestration/pkg/api/plugins/v1alpha1/protobufs"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"

	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/klog/v2"

	"github.com/intel/intent-driven-orchestration/pkg/planner/actuators"
)

// NewPluginManagerServer initializes new plugin manager server.
func NewPluginManagerServer(actuators []actuators.Actuator, endpoint string, port int) *PluginManagerServer {
	return &PluginManagerServer{
		actuators:                actuators,
		endpoint:                 endpoint,
		port:                     port,
		registeredPlugins:        make(PluginMap),
		registeredPluginsRetries: make(map[string]int),
		stop:                     make(chan struct{}),
		reconcilePeriod:          5 * time.Second, // TODO: make configurable.
		retries:                  3,               // TODO: make configurable.
	}
}

// Register registration callback triggered when the server received a new register rpc call from a plugin
func (pm *PluginManagerServer) Register(ctx context.Context, r *protobufs.RegisterRequest) (*protobufs.RegistrationStatusResponse, error) {
	resp := &protobufs.RegistrationStatusResponse{
		PluginRegistered: false,
		Error:            "",
	}

	if err := requirePluginAuth(ctx, pm.authToken); err != nil {
		return resp, err
	}

	if r == nil || r.PInfo == nil || r.PInfo.Name == "" || r.PInfo.Type != protobufs.PluginType_ACTUATOR {
		return resp, status.Error(codes.InvalidArgument, "missing or invalid plugin information")
	}
	host, portText, err := net.SplitHostPort(r.PInfo.Endpoint)
	port, portErr := strconv.Atoi(portText)
	if err != nil || portErr != nil || host == "" || port < 1 || port > 65535 {
		return resp, status.Error(codes.InvalidArgument, "invalid callback endpoint")
	}
	for _, actuator := range pm.actuators {
		if actuator.Name() == r.PInfo.Name {
			return resp, status.Error(codes.AlreadyExists, "plugin name belongs to a built-in actuator")
		}
	}
	if r.PInfo.SupportedVersions != pluginVersion {
		resp.Error = fmt.Sprintf("Unsupported plugin version: %s.", r.PInfo.SupportedVersions)
		return resp, nil
	}
	// we do not allow plugin registration with the same name
	ok := false
	pm.mu.Lock()
	_, ok = pm.registeredPlugins[r.PInfo.Name]
	pm.mu.Unlock()
	if !ok {
		aClientStub, err := newActuatorClientStub(r.PInfo, pm.retries, pm.authToken)
		if err != nil {
			resp.Error = fmt.Sprintf("Actuator Client Stub Error: %s.", err)
			return resp, nil
		}
		pm.mu.Lock()
		if _, exists := pm.registeredPlugins[r.PInfo.Name]; exists {
			pm.mu.Unlock()
			aClientStub.stop()
			return resp, status.Error(codes.AlreadyExists, "plugin is already registered")
		}
		pm.registeredPlugins[r.PInfo.Name] = aClientStub
		pm.mu.Unlock()
		resp.PluginRegistered = true

	} else {
		klog.Warningf("Plugin %s is already registered.", r.PInfo.Name)
		resp.Error = "Plugin is already registered."
	}
	return resp, nil
}

// refreshRegisteredPlugin checks if registered plugins have healthy connection, if not they are removed from the registered list
func (pm *PluginManagerServer) refreshRegisteredPlugin(retries int) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	var toBeDeleted []string
	for pName, a := range pm.registeredPlugins {
		if a.clientConn.GetState() != connectivity.Ready {
			_, ok := pm.registeredPluginsRetries[pName]
			if !ok {
				pm.registeredPluginsRetries[pName] = 0
			}
			if pm.registeredPluginsRetries[pName] >= retries {
				toBeDeleted = append(toBeDeleted, a.pluginInfo.Name)
			}
			pm.registeredPluginsRetries[pName]++
		} else {
			pm.registeredPluginsRetries[pName] = 0
		}
	}
	klog.V(1).Infof("Active plugins vs to be removed plugins: %d/%d", len(pm.registeredPlugins), len(toBeDeleted))
	for _, k := range toBeDeleted {
		delete(pm.registeredPlugins, k)
		delete(pm.registeredPluginsRetries, k)
	}
}

// Iter a thread-safe iterator over registered actuators which can apply a functor f
func (pm *PluginManagerServer) Iter(f func(a actuators.Actuator)) {
	for _, a := range pm.actuators {
		f(a)
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, a := range pm.registeredPlugins {
		f(a)
	}
}

// Start starts the grpc server for the actuator
func (pm *PluginManagerServer) Start() error {
	authToken, err := getPluginAuthToken()
	if err != nil {
		return err
	}
	pm.authToken = authToken
	tlsCredentials, err := pluginTLSCredentials()
	if err != nil {
		return err
	}

	sock, err := net.Listen("tcp", fmt.Sprintf(":%d", pm.port))
	if err != nil {
		return err
	}

	pm.wg.Add(1)
	pm.server = grpc.NewServer(grpc.Creds(tlsCredentials))
	protobufs.RegisterRegistrationServer(pm.server, pm)

	go func() {
		defer pm.wg.Done()
		err = pm.server.Serve(sock)
		if err != nil {
			klog.ErrorS(err, "Error during serving.")
		}
	}()
	go wait.Until(func() { pm.refreshRegisteredPlugin(pm.retries) }, pm.reconcilePeriod, pm.stop)
	var lastDialErr error
	err = wait.PollUntilContextTimeout(context.Background(), 1*time.Second, 10*time.Second, true, func(_ context.Context) (bool, error) { // TODO: make configurable.
		var conn *grpc.ClientConn
		// nolint:staticcheck // SA1019: grpc.Dial is deprecated — but supported in 1.0; for GRPC 2.0 we'll need to check if the connection is ready.
		conn, lastDialErr = grpc.Dial(fmt.Sprintf("localhost:%d", pm.port), grpc.WithTransportCredentials(tlsCredentials))
		if lastDialErr != nil {
			// nolint:nilerr
			return false, nil
		}
		conn.Close()
		return true, nil
	})
	if err != nil {
		klog.ErrorS(err, "Timeout occurred while checking plugin manager server connection health.")
	}
	if lastDialErr != nil {
		return lastDialErr
	}

	klog.Infof("Starting to serve on endpoint %s:%d.", pm.endpoint, pm.port)
	return nil
}

// Stop stops the plugin manager registration server and closes all outgoing plugin connections
func (pm *PluginManagerServer) Stop() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, p := range pm.registeredPlugins {
		p.stop()
	}

	if pm.server == nil {
		return nil
	}
	pm.server.Stop()
	pm.wg.Wait()
	close(pm.stop)
	pm.server = nil
	return nil
}
