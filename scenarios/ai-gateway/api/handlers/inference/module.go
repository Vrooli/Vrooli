package inference

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"

	"ai-gateway/internal/identity"
	"ai-gateway/internal/inference"
	"ai-gateway/internal/module"
)

var ProtoFile = inferencev1.File_ai_gateway_v1_inference_inference_proto

type Deps struct {
	Service                    *inference.Service
	RunCallerVerifier          RunCallerVerifier
	RunInferencePolicyResolver RunInferencePolicyResolver
	RunCreditAssertionIssuer   RunCreditAssertionIssuer
	ProviderAccountResolver    ProviderAccountResolver
	RunBudgetLedger            inference.RunBudgetLedger
}

func Module(deps Deps) module.Module {
	if deps.Service == nil {
		deps.Service = inference.NewService(nil)
	}
	if deps.RunCallerVerifier == nil {
		deps.RunCallerVerifier = identity.NewLPBSConsumerProvider("")
	}
	handler := NewConnectHandler(deps.Service, deps.RunCallerVerifier)
	if deps.RunInferencePolicyResolver == nil {
		deps.RunInferencePolicyResolver = NewAgentManagerRunInferencePolicyResolver()
	}
	handler.SetRunInferencePolicyResolver(deps.RunInferencePolicyResolver)
	if deps.RunCreditAssertionIssuer == nil {
		deps.RunCreditAssertionIssuer = NewAgentManagerRunCreditAssertionIssuer()
	}
	handler.SetRunCreditAssertionIssuer(deps.RunCreditAssertionIssuer)
	if deps.ProviderAccountResolver == nil {
		deps.ProviderAccountResolver = NewIntegrationHubProviderAccountResolver()
	}
	handler.SetProviderAccountResolver(deps.ProviderAccountResolver)
	handler.SetRunBudgetLedger(deps.RunBudgetLedger)
	connectPath, connectHandler := inferenceconnect.NewInferenceServiceHandler(handler)
	residencyPath, residencyHandler := inferenceconnect.NewResidencyServiceHandler(handler)
	return module.Module{
		Name: "inference",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			connectx.RegisterServices(r, connectx.ServiceMount{Path: residencyPath, Handler: residencyHandler})
		},
		Endpoints: Endpoints,
	}
}

func Schema() string { return inference.AttemptSchema() }
