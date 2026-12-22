//go:build android

package profile

import (
	"context"

	"github.com/safing/portmaster/service/intel"
	"github.com/safing/portmaster/service/profile/endpoints"
)

// EndpointRuleSource returns the key of the profile whose rules decide on the entity.
// It must check the layers like MatchEndpoint, with the layered profile read locked.
func (lp *LayeredProfile) EndpointRuleSource(ctx context.Context, entity *intel.Entity, inbound bool) string {
	for _, layer := range lp.layers {
		rules := layer.endpoints
		if inbound {
			rules = layer.serviceEndpoints
		}
		if !rules.IsSet() {
			continue
		}
		if result, _ := rules.Match(ctx, entity); endpoints.IsDecision(result) {
			return layer.Key()
		}
	}
	return MakeProfileKey(SourceSpecial, globalConfigProfileID)
}
