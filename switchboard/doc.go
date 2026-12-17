// Package switchboard provides the unified SDK with which downstream services integrate with Mosavi-Switchboard-Service.
//
// # Background
//
// Switchboard is the WebSocket gateway for client connections; messages flow in two directions between clients and the downstream business
// services, both over Redis Streams:
//
//   - Direction A (Switchboard → Service): client online/offline events (PresenceEvent) +
//     business messages initiated by clients (ClientEnvelope). Switchboard writes them to the service stream
//     gwsvc:stream:{Category} (package svcstream); Run consumes that stream and calls the Handler.
//   - Direction B (Service → client): messages that the business side pushes to clients. SendForward / SendForwardWith /
//     Broadcast write them to the ws-gateway shard streams (package pushstream), skipping users that are not online
//     in the gateway registry.
//
// This package replaces the hand-written stream / Redis plumbing code inside each service;
// an application only has to implement the Handler callbacks and call SendForward / Broadcast to integrate.
//
// # Basic usage
//
//	cfg := switchboard.Config{
//	    Category:   "channel",      // a pre deployment uses "pre-channel"
//	    InstanceID: os.Getenv("ECS_TASK_ID"),
//	    Redis:      switchboard.RedisConfig{Addr: "redis.internal:6379"},
//	}
//	handler := switchboard.Handler{
//	    OnPresence: func(ctx context.Context, ev switchboard.PresenceEvent) error {
//	        // business logic: push missed messages when the user comes online
//	        return nil
//	    },
//	}
//	c, err := switchboard.New(cfg)
//	if err != nil { return err }
//	go c.Run(ctx, handler)
//	defer c.Stop(shutdownCtx)
//
//	// push initiated by the business side
//	_ = c.SendForward(ctx, []string{pubkey}, payload, encryptKey)
//
// # Environment isolation
//
// pre / prod isolation is decided entirely by the deployment: a prod deployment sets Category = "channel" and a pre deployment sets
// Category = "pre-channel". The Switchboard server reads the categories registered in gwsvc:routes
// to decide which base categories have a pre-* variant; the SDK itself has no notion of an environment field.
//
// # Protocol relationship with the Switchboard repository
//
// PresenceEvent / ClientEnvelope in this package describe the Direction A message bodies that Switchboard writes to the service streams;
// the Switchboard repository (internal/model/rum) defines the same JSON fields on its side, and both sides must be changed together.
package switchboard
