package execute

import (
	"context"
	"fmt"

	"github.com/smartcontractkit/libocr/commontypes"
	"github.com/smartcontractkit/libocr/offchainreporting2plus/ocr3types"
	ragep2ptypes "github.com/smartcontractkit/libocr/ragep2p/types"

	"github.com/smartcontractkit/chainlink-common/pkg/beholder"
	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	"github.com/smartcontractkit/chainlink-common/pkg/types"
	"github.com/smartcontractkit/chainlink-common/pkg/types/core"

	cciptypes "github.com/smartcontractkit/chainlink-common/pkg/types/ccipocr3"

	"github.com/smartcontractkit/chainlink-ccip/execute/metrics"
	"github.com/smartcontractkit/chainlink-ccip/execute/tokendata/observer"
	"github.com/smartcontractkit/chainlink-ccip/internal/plugintypes"
	"github.com/smartcontractkit/chainlink-ccip/internal/reader"
	"github.com/smartcontractkit/chainlink-ccip/pkg/contractreader"
	"github.com/smartcontractkit/chainlink-ccip/pkg/logutil"
	readerpkg "github.com/smartcontractkit/chainlink-ccip/pkg/reader"
	"github.com/smartcontractkit/chainlink-ccip/pluginconfig"
)

// ExecuteOffchainConfigLoaded is the startup milestone carrying the resolved
// (post-defaults) execute offchain config; the log-analysis tooling reads its
// cadences to derive health thresholds.
const ExecuteOffchainConfigLoaded = "Execute Offchain Config"

const (
	// Estimated maximum number of source chains the system will support.
	// This value should be adjusted as we approach supporting that number of chains.
	// Its primary purpose is to assist in defining the limits below.
	estimatedMaxNumberOfSourceChains = 900

	// maxQueryLength is set to disable queries because they are not used.
	maxQueryLength = 0

	maxObservationLength = ocr3types.MaxMaxObservationLength
	// lenientMaxObservationLength is set to value that's lower than the maxObservationLength
	// Using lower value to allow for some space while observing without hitting the max.
	// This simplifies the truncation logic needed when observation hits this lenientMax. If it's exact
	// we'll need to take care of more corner cases and truncation logic becomes more complex
	// It's recommended from research to not exceed 50% of the maxObservationLength
	// PLEASE CHANGE WITH CAUTION.
	lenientMaxObservationLength = maxObservationLength * 50 / 100

	// maxOutcomeLength is set to the maximum size of an outcome
	// check factory_test for the calculation. This is not limited because
	// these are not sent over the network.
	maxOutcomeLength = ocr3types.MaxMaxOutcomeLength

	// maxReportLength is set to an estimate of a maximum report size.
	// This can be tuned over time, it may be more efficient to have
	// smaller reports.

	maxReportLength = ocr3types.MaxMaxReportLength // allowing large reports for now

	// maxReportCount controls how many OCR3 reports can be returned. Note that
	// the actual exec report type (ExecutePluginReport) may contain multiple
	// per-source-chain reports. These are not limited by this value.
	maxReportCount = 50

	// lenientMaxMsgsPerObs is set to the maximum number of messages that can be observed in one observation, this is a bit
	// lenient and acts as an indicator other than a hard limit.
	lenientMaxMsgsPerObs = 100
)

// PluginFactory implements common ReportingPluginFactory and is used for (re-)initializing commit plugin instances.
type PluginFactory struct {
	baseLggr                   logger.Logger
	donID                      plugintypes.DonID
	ocrConfig                  reader.OCR3ConfigWithMeta
	execCodec                  cciptypes.ExecutePluginCodec
	msgHasher                  cciptypes.MessageHasher
	addrCodec                  cciptypes.AddressCodec
	homeChainReader            reader.HomeChain
	estimateProvider           cciptypes.EstimateProvider
	tokenDataEncoder           cciptypes.TokenDataEncoder
	looppCCIPProviderSupported map[string]bool // chainFamily -> supported
	chainAccessors             map[cciptypes.ChainSelector]cciptypes.ChainAccessor
	extendedReaders            map[cciptypes.ChainSelector]contractreader.Extended
	chainWriters               map[cciptypes.ChainSelector]types.ContractWriter
}

type PluginFactoryParams struct {
	Lggr                       logger.Logger
	DonID                      plugintypes.DonID
	OcrConfig                  reader.OCR3ConfigWithMeta
	ExecCodec                  cciptypes.ExecutePluginCodec
	MsgHasher                  cciptypes.MessageHasher
	AddrCodec                  cciptypes.AddressCodec
	HomeChainReader            reader.HomeChain
	TokenDataEncoder           cciptypes.TokenDataEncoder
	LOOPPCCIPProviderSupported map[string]bool // chainFamily -> supported
	ChainAccessors             map[cciptypes.ChainSelector]cciptypes.ChainAccessor
	EstimateProvider           cciptypes.EstimateProvider
	ExtendedReaders            map[cciptypes.ChainSelector]contractreader.Extended
	ContractWriters            map[cciptypes.ChainSelector]types.ContractWriter
}

// NewExecutePluginFactory creates a new PluginFactory instance. For execute plugin, oracle instances are not managed by
// the factory. It is safe to assume that a factory instance will create exactly one plugin instance.
func NewExecutePluginFactory(params PluginFactoryParams) *PluginFactory {
	return &PluginFactory{
		baseLggr:                   params.Lggr,
		donID:                      params.DonID,
		ocrConfig:                  params.OcrConfig,
		execCodec:                  params.ExecCodec,
		msgHasher:                  params.MsgHasher,
		addrCodec:                  params.AddrCodec,
		homeChainReader:            params.HomeChainReader,
		estimateProvider:           params.EstimateProvider,
		tokenDataEncoder:           params.TokenDataEncoder,
		looppCCIPProviderSupported: params.LOOPPCCIPProviderSupported,
		chainAccessors:             params.ChainAccessors,
		extendedReaders:            params.ExtendedReaders,
		chainWriters:               params.ContractWriters,
	}
}

func (p PluginFactory) NewReportingPlugin(
	ctx context.Context, config ocr3types.ReportingPluginConfig,
) (ocr3types.ReportingPlugin[[]byte], ocr3types.ReportingPluginInfo, error) {
	lggr := logutil.WithPluginConstants(p.baseLggr, "Execute", p.donID, config.OracleID, config.ConfigDigest)

	offchainConfig, err := pluginconfig.DecodeExecuteOffchainConfig(config.OffchainConfig)
	if err != nil {
		return nil, ocr3types.ReportingPluginInfo{}, fmt.Errorf("failed to decode exec offchain config: %w", err)
	}

	if err = offchainConfig.ApplyDefaultsAndValidate(); err != nil {
		return nil, ocr3types.ReportingPluginInfo{}, fmt.Errorf("failed to validate exec offchain config: %w", err)
	}

	// Logged post-defaults so the resolved cadences the log-analysis tooling reads
	// (e.g. MessageVisibilityInterval) reflect what the plugin actually runs with.
	lggr.Infow(ExecuteOffchainConfigLoaded, "offchainConfig", offchainConfig)

	var oracleIDToP2PID = make(map[commontypes.OracleID]ragep2ptypes.PeerID)
	for oracleID, node := range p.ocrConfig.Config.Nodes {
		oracleIDToP2PID[commontypes.OracleID(oracleID)] = node.P2pID
	}

	// Validate that the readerFacades were already wrapped in the Extended interface from core.
	readerFacades := make(map[cciptypes.ChainSelector]contractreader.ContractReaderFacade)
	for chain, cr := range p.extendedReaders {
		readerFacades[chain] = cr
	}

	//nolint:staticcheck // TODO: migrate off the deprecated global and pass a *beholder.Client from the caller.
	bhClient := beholder.GetClient().ForPackage("ocr3-ccip-execute")

	ccipReader, err := readerpkg.NewCCIPChainReader(
		ctx,
		logutil.WithComponent(lggr, "CCIPReader"),
		p.chainAccessors,
		readerFacades,
		p.chainWriters,
		p.ocrConfig.Config.ChainSelector,
		p.ocrConfig.Config.OfframpAddress,
		p.addrCodec,
		offchainConfig.PopulateTxHashEnabled,
		bhClient.Meter,
	)
	if err != nil {
		return nil, ocr3types.ReportingPluginInfo{}, fmt.Errorf("failed to create ccip reader: %w", err)
	}

	tokenDataObserver, err := observer.NewConfigBasedCompositeObservers(
		ctx,
		logutil.WithComponent(lggr, "TokenDataObserver"),
		p.ocrConfig.Config.ChainSelector,
		offchainConfig.TokenDataObservers,
		p.tokenDataEncoder,
		p.looppCCIPProviderSupported,
		p.chainAccessors,
		p.extendedReaders,
		p.addrCodec,
	)
	if err != nil {
		return nil, ocr3types.ReportingPluginInfo{}, fmt.Errorf("failed to create token data observer: %w", err)
	}

	metricsReporter, err := metrics.NewPromReporter(lggr, p.ocrConfig.Config.ChainSelector, bhClient)
	if err != nil {
		return nil, ocr3types.ReportingPluginInfo{}, fmt.Errorf("failed to create metrics reporter: %w", err)
	}

	// Track LOOPP enablement status via Beholder
	metricsReporter.TrackLooppProviderSupported(p.looppCCIPProviderSupported)

	return NewPlugin(
		p.donID,
		config,
		offchainConfig,
		p.ocrConfig.Config.ChainSelector,
		oracleIDToP2PID,
		ccipReader,
		p.execCodec,
		p.msgHasher,
		p.homeChainReader,
		tokenDataObserver,
		p.estimateProvider,
		lggr,
		metricsReporter,
		p.addrCodec,
	), ocr3types.ReportingPluginInfo{
		Name: "CCIPRoleExecute",
		Limits: ocr3types.ReportingPluginLimits{
			// No query for this execute implementation.
			MaxQueryLength:       maxQueryLength,
			MaxObservationLength: maxObservationLength,
			MaxOutcomeLength:     maxOutcomeLength,
			MaxReportLength:      maxReportLength,
			MaxReportCount:       maxReportCount,
		},
	}, nil
}

func (p PluginFactory) Name() string {
	panic("implement me")
}

func (p PluginFactory) Start(ctx context.Context) error {
	panic("implement me")
}

func (p PluginFactory) Close() error {
	panic("implement me")
}

func (p PluginFactory) Ready() error {
	panic("implement me")
}

func (p PluginFactory) HealthReport() map[string]error {
	panic("implement me")
}

// Interface compatibility checks.
var _ core.OCR3ReportingPluginFactory = &PluginFactory{}
