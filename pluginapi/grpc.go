package pluginapi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	pb "github.com/metruzanca/get-hired/pluginapi/gen"
	"google.golang.org/grpc"
)

// leadsPlugin adapts Leads to go-plugin's GRPCPlugin interface. On the plugin
// side Impl is set; on the host side it is nil and GRPCClient returns the
// RPC-backed client.
type leadsPlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	impl Leads
}

var _ goplugin.GRPCPlugin = (*leadsPlugin)(nil)

func (p *leadsPlugin) GRPCServer(broker *goplugin.GRPCBroker, s *grpc.Server) error {
	pb.RegisterLeadsServer(s, &grpcLeadsServer{impl: p.impl, broker: broker})
	return nil
}

func (p *leadsPlugin) GRPCClient(ctx context.Context, broker *goplugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return &grpcLeadsClient{client: pb.NewLeadsClient(c), broker: broker}, nil
}

// ---- plugin side: serve Leads, dial the host back for Host ----

type grpcLeadsServer struct {
	pb.UnimplementedLeadsServer

	impl   Leads
	broker *goplugin.GRPCBroker

	mu         sync.Mutex
	hostID     uint32
	hostConn   *grpc.ClientConn
	hostClient *grpcHostClient
}

func (s *grpcLeadsServer) Meta(context.Context, *pb.MetaRequest) (*pb.MetaResponse, error) {
	m := s.impl.Meta()
	return &pb.MetaResponse{
		Name:       m.Name,
		ApiVersion: m.APIVersion,
		Summary:    m.Summary,
		Title:      m.Title,
		Sources:    toPBSources(m.Sources),
	}, nil
}

func (s *grpcLeadsServer) Fetch(ctx context.Context, req *pb.FetchRequest) (*pb.FetchResponse, error) {
	host, err := s.host(req.HostServer)
	if err != nil {
		return &pb.FetchResponse{Error: toPBError(err)}, nil
	}
	res, err := s.impl.Fetch(ctx, FetchRequest{
		SourceURL: req.SourceUrl,
		PageURL:   req.PageUrl,
	}, host)
	if err != nil {
		return &pb.FetchResponse{Error: toPBError(err)}, nil
	}
	out := make([]*pb.Lead, 0, len(res.Leads))
	for _, l := range res.Leads {
		out = append(out, &pb.Lead{
			ExternalId:   l.ExternalID,
			Url:          l.URL,
			Title:        l.Title,
			Body:         l.Body,
			Author:       l.Author,
			PostedAtUnix: l.PostedAt.Unix(),
			Links:        l.Links,
		})
	}
	return &pb.FetchResponse{
		Leads:       out,
		SourceTitle: res.SourceTitle,
		NextPageUrl: res.NextPageURL,
	}, nil
}

// host returns a cached connection to the host's Host service. The host uses
// one broker id for the lifetime of the plugin, so the connection is dialed
// once and reused.
func (s *grpcLeadsServer) host(id uint32) (Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hostClient != nil && s.hostID == id {
		return s.hostClient, nil
	}
	if s.hostConn != nil {
		_ = s.hostConn.Close()
		s.hostConn = nil
		s.hostClient = nil
	}
	conn, err := s.broker.Dial(id)
	if err != nil {
		return nil, fmt.Errorf("dial host: %w", err)
	}
	s.hostID = id
	s.hostConn = conn
	s.hostClient = &grpcHostClient{client: pb.NewHostClient(conn)}
	return s.hostClient, nil
}

// ---- host side: the Leads the rest of get-hired sees ----

type grpcLeadsClient struct {
	client pb.LeadsClient
	broker *goplugin.GRPCBroker

	hostOnce sync.Once
	hostID   uint32
}

func (c *grpcLeadsClient) Meta() Meta {
	resp, err := c.client.Meta(context.Background(), &pb.MetaRequest{})
	if err != nil {
		return Meta{}
	}
	return Meta{
		Name:       resp.Name,
		APIVersion: resp.ApiVersion,
		Title:      resp.Title,
		Summary:    resp.Summary,
		Sources:    fromPBSources(resp.Sources),
	}
}

func toPBSources(sources []Source) []*pb.Source {
	out := make([]*pb.Source, 0, len(sources))
	for _, s := range sources {
		out = append(out, &pb.Source{Title: s.Title, Url: s.URL})
	}
	return out
}

func fromPBSources(sources []*pb.Source) []Source {
	out := make([]Source, 0, len(sources))
	for _, s := range sources {
		out = append(out, Source{Title: s.Title, URL: s.Url})
	}
	return out
}

func (c *grpcLeadsClient) Fetch(ctx context.Context, req FetchRequest, h Host) (FetchResult, error) {
	hostID := c.ensureHost(h)
	resp, err := c.client.Fetch(ctx, &pb.FetchRequest{
		SourceUrl:  req.SourceURL,
		PageUrl:    req.PageURL,
		HostServer: hostID,
	}, grpc.MaxCallRecvMsgSize(32<<20))
	if err != nil {
		return FetchResult{}, err
	}
	if resp.Error != nil {
		return FetchResult{}, fromPBError(resp.Error)
	}
	out := make([]Lead, 0, len(resp.Leads))
	for _, l := range resp.Leads {
		var posted time.Time
		if l.PostedAtUnix > 0 {
			posted = time.Unix(l.PostedAtUnix, 0).UTC()
		}
		out = append(out, Lead{
			ExternalID: l.ExternalId,
			URL:        l.Url,
			Title:      l.Title,
			Body:       l.Body,
			Author:     l.Author,
			PostedAt:   posted,
			Links:      l.Links,
		})
	}
	return FetchResult{
		Leads:       out,
		SourceTitle: resp.SourceTitle,
		NextPageURL: resp.NextPageUrl,
	}, nil
}

// ensureHost starts the Host service for this plugin once and returns its
// broker id. The plugin dials the id and caches the connection.
func (c *grpcLeadsClient) ensureHost(h Host) uint32 {
	c.hostOnce.Do(func() {
		c.hostID = c.broker.NextId()
		srv := &grpcHostServer{impl: h}
		go c.broker.AcceptAndServe(c.hostID, func(opts []grpc.ServerOption) *grpc.Server {
			opts = append(opts,
				grpc.MaxRecvMsgSize(32<<20),
				grpc.MaxSendMsgSize(32<<20),
			)
			s := grpc.NewServer(opts...)
			pb.RegisterHostServer(s, srv)
			return s
		})
	})
	return c.hostID
}

// ---- Host implementation shared by both sides ----

type grpcHostServer struct {
	pb.UnimplementedHostServer
	impl Host
}

func (s *grpcHostServer) Do(ctx context.Context, req *pb.HTTPRequest) (*pb.HTTPResponse, error) {
	if s.impl == nil {
		return &pb.HTTPResponse{Status: 500}, nil
	}
	resp, err := s.impl.Do(ctx, HTTPRequest{
		Method:     req.Method,
		URL:        req.Url,
		Headers:    req.Headers,
		Body:       req.Body,
		NoRedirect: req.NoRedirect,
		UserAgent:  req.UserAgent,
	})
	if err != nil {
		return nil, err
	}
	return &pb.HTTPResponse{
		Status:       int32(resp.Status),
		Headers:      resp.Headers,
		Body:         resp.Body,
		RateLimited:  resp.RateLimited,
		RetryAfterMs: resp.RetryAfter.Milliseconds(),
	}, nil
}

func (s *grpcHostServer) Log(_ context.Context, req *pb.LogRequest) (*pb.LogResponse, error) {
	if s.impl != nil {
		s.impl.Logf("%s", req.Message)
	}
	return &pb.LogResponse{}, nil
}

func (s *grpcHostServer) Setting(ctx context.Context, req *pb.SettingRequest) (*pb.SettingResponse, error) {
	if s.impl == nil {
		return &pb.SettingResponse{}, nil
	}
	value, err := s.impl.Setting(ctx, req.Key)
	if err != nil {
		return nil, err
	}
	return &pb.SettingResponse{Value: value}, nil
}

type grpcHostClient struct {
	client pb.HostClient
}

func (c *grpcHostClient) Do(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	resp, err := c.client.Do(ctx, &pb.HTTPRequest{
		Method:     req.Method,
		Url:        req.URL,
		Headers:    req.Headers,
		Body:       req.Body,
		NoRedirect: req.NoRedirect,
		UserAgent:  req.UserAgent,
	}, grpc.MaxCallRecvMsgSize(32<<20))
	if err != nil {
		return HTTPResponse{}, err
	}
	return HTTPResponse{
		Status:      int(resp.Status),
		Headers:     resp.Headers,
		Body:        resp.Body,
		RateLimited: resp.RateLimited,
		RetryAfter:  time.Duration(resp.RetryAfterMs) * time.Millisecond,
	}, nil
}

func (c *grpcHostClient) Logf(format string, args ...any) {
	_, _ = c.client.Log(context.Background(), &pb.LogRequest{Message: fmt.Sprintf(format, args...)})
}

func (c *grpcHostClient) Setting(ctx context.Context, key string) (string, error) {
	resp, err := c.client.Setting(ctx, &pb.SettingRequest{Key: key})
	if err != nil {
		return "", err
	}
	return resp.Value, nil
}

// ---- error conversions ----

func toPBError(err error) *pb.PluginError {
	if err == nil {
		return nil
	}
	var rl *RateLimit
	if errors.As(err, &rl) {
		return &pb.PluginError{
			Message:      err.Error(),
			RateLimited:  true,
			RetryAfterMs: rl.RetryAfter.Milliseconds(),
			StatusCode:   int32(rl.Status),
		}
	}
	var se *StatusError
	if errors.As(err, &se) {
		return &pb.PluginError{Message: err.Error(), StatusCode: int32(se.Code)}
	}
	return &pb.PluginError{Message: err.Error()}
}

func fromPBError(e *pb.PluginError) error {
	switch {
	case e.RateLimited:
		return &RateLimit{
			Status:     int(e.StatusCode),
			RetryAfter: time.Duration(e.RetryAfterMs) * time.Millisecond,
		}
	case e.StatusCode != 0:
		return &StatusError{Code: int(e.StatusCode)}
	default:
		return &plainError{msg: e.Message}
	}
}
