package chainaccessor

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"

	"github.com/smartcontractkit/chainlink-common/pkg/logger"
	"github.com/smartcontractkit/chainlink-common/pkg/types"
	"github.com/smartcontractkit/chainlink-common/pkg/types/ccip/consts"
	cciptypes "github.com/smartcontractkit/chainlink-common/pkg/types/ccipocr3"
	"github.com/smartcontractkit/chainlink-common/pkg/types/query"
	"github.com/smartcontractkit/chainlink-common/pkg/types/query/primitives"

	"github.com/smartcontractkit/chainlink-ccip/internal/libs/slicelib"
	"github.com/smartcontractkit/chainlink-ccip/pkg/contractreader"
	"github.com/smartcontractkit/chainlink-ccip/pkg/logutil"
)

const destChainSelectorKey = "destChainSelector"

// Analyzer-relevant log messages. Data-access milestones (what was actually read) and
// nonce-retrieval anomalies; each must equal the logged msg exactly.
const (
	// MsgQueriedMessages: messages read between sequence numbers.
	MsgQueriedMessages = "queried messages between sequence numbers"
	// MsgUnexpectedNumNonces: a nonce batch returned an unexpected number of results.
	MsgUnexpectedNumNonces = "unexpected number of nonces"
	// MsgInvalidNonceValue: a nonce value could not be interpreted.
	MsgInvalidNonceValue = "invalid nonce value returned"
)

// DefaultAccessor is an implementation of cciptypes.ChainAccessor that allows the CCIPReader
// to cutover and migrate away from depending directly on contract reader and contract writer.
type DefaultAccessor struct {
	lggr           logger.Logger
	chainSelector  cciptypes.ChainSelector
	contractReader contractreader.Extended
	contractWriter types.ContractWriter
	addrCodec      cciptypes.AddressCodec
}

var _ cciptypes.ChainAccessor = (*DefaultAccessor)(nil)

func NewDefaultAccessor(
	lggr logger.Logger,
	chainSelector cciptypes.ChainSelector,
	contractReader contractreader.Extended,
	contractWriter types.ContractWriter,
	addrCodec cciptypes.AddressCodec,
) (cciptypes.ChainAccessor, error) {
	if contractReader == nil {
		return nil, fmt.Errorf("contractReader cannot be nil")
	}
	if contractWriter == nil {
		return nil, fmt.Errorf("contractWriter cannot be nil")
	}

	sLggr := logger.Sugared(lggr).Named("DefaultAccessor").Named(chainSelector.String())
	return &DefaultAccessor{
		lggr:           sLggr,
		chainSelector:  chainSelector,
		contractReader: contractReader,
		contractWriter: contractWriter,
		addrCodec:      addrCodec,
	}, nil
}

func (l *DefaultAccessor) GetContractAddress(contractName string) ([]byte, error) {
	bindings := l.contractReader.GetBindings(contractName)
	if len(bindings) != 1 {
		return nil, fmt.Errorf("expected one binding for the %s contract, got %d", contractName, len(bindings))
	}

	addressBytes, err := l.addrCodec.AddressStringToBytes(bindings[0].Binding.Address, l.chainSelector)
	if err != nil {
		return nil, fmt.Errorf("convert address %s to bytes: %w", bindings[0].Binding.Address, err)
	}

	return addressBytes, nil
}

// GetAllConfigsLegacy retrieves all the configs for a given chain. It is a flexible
// function that can handles the fetching for both source and destination chains. If
// fetching configs from a destination chain, then it will also fetch the SourceChainConfigs for
// that dest chain for the provided sourceChainSelectors.
func (l *DefaultAccessor) GetAllConfigsLegacy(
	ctx context.Context,
	destChainSelector cciptypes.ChainSelector,
	sourceChainSelectors []cciptypes.ChainSelector,
) (cciptypes.ChainConfigSnapshot, map[cciptypes.ChainSelector]cciptypes.SourceChainConfig, error) {
	lggr := logger.With(
		l.lggr,
		logutil.FieldDestChain, destChainSelector,
		logutil.FieldSourceChain, l.chainSelector,
	)

	var configRequests contractreader.ExtendedBatchGetLatestValuesRequest
	var standardOffRampRequestCount int
	if l.chainSelector == destChainSelector {
		lggr.Debugw("getting ChainConfigSnapshot and OffRamp SourceChainConfigs for destination chain")
		configRequests, standardOffRampRequestCount = prepareDestChainRequest(sourceChainSelectors)
	} else {
		lggr.Debugw("getting ChainConfigSnapshot for a source chain")
		configRequests = prepareSourceChainRequest(destChainSelector)
	}

	batchResult, skipped, err := l.contractReader.ExtendedBatchGetLatestValues(ctx, configRequests, true)
	if err != nil {
		return cciptypes.ChainConfigSnapshot{}, nil,
			fmt.Errorf("batch config fetch for chain: %s: %w", l.chainSelector, err)
	}

	if len(skipped) > 0 {
		lggr.Debugw("chain reader skipped some config requests", "skipped", skipped)
	}

	// Process standard results (ChainConfigSnapshot)
	standardResultsCopy := extractStandardChainConfigResults(batchResult, standardOffRampRequestCount)
	standardConfigs, err := processConfigResults(lggr, l.chainSelector, destChainSelector, standardResultsCopy)
	if err != nil {
		if isNoBindingsError(err) {
			lggr.Debugw("no bindings while processing chain config snapshot, ignore if contracts are not synced yet",
				"err", err)
		} else {
			lggr.Errorw("failed to process chain config snapshot results", "err", err)
		}
		standardConfigs = cciptypes.ChainConfigSnapshot{}
	}

	// Process source chain config results
	sourceChainConfigs := processSourceChainConfigResults(
		lggr,
		batchResult,
		standardOffRampRequestCount,
		sourceChainSelectors,
	)
	return standardConfigs, sourceChainConfigs, nil
}

// extractStandardChainConfigResults creates a copy of the batch results with only the standard
// chain config results (limiting OffRamp results to the standard count)
func extractStandardChainConfigResults(
	batchResult types.BatchGetLatestValuesResult,
	standardOffRampRequestCount int,
) types.BatchGetLatestValuesResult {
	chainConfigResultsCopy := make(types.BatchGetLatestValuesResult)

	for contract, results := range batchResult {
		if contract.Name == consts.ContractNameOffRamp && len(results) > standardOffRampRequestCount {
			// Only include the standard results (first N results)
			chainConfigResultsCopy[contract] = results[:standardOffRampRequestCount]
		} else {
			// Copy as-is
			chainConfigResultsCopy[contract] = results
		}
	}

	return chainConfigResultsCopy
}

func prepareDestChainRequest(
	sourceChainSelectors []cciptypes.ChainSelector,
) (contractreader.ExtendedBatchGetLatestValuesRequest, int) {
	var (
		commitLatestOCRConfig cciptypes.OCRConfigResponse
		execLatestOCRConfig   cciptypes.OCRConfigResponse
		staticConfig          cciptypes.OffRampStaticChainConfig
		dynamicConfig         cciptypes.OffRampDynamicChainConfig
		rmnRemoteAddress      []byte
		cursedSubjects        cciptypes.RMNCurseResponse
	)

	// Construct the "standard" config requests for the destination chain
	requests := contractreader.ExtendedBatchGetLatestValuesRequest{
		consts.ContractNameOffRamp: {
			{
				ReadName: consts.MethodNameOffRampLatestConfigDetails,
				Params: map[string]any{
					"ocrPluginType": consts.PluginTypeCommit,
				},
				ReturnVal: &commitLatestOCRConfig,
			},
			{
				ReadName: consts.MethodNameOffRampLatestConfigDetails,
				Params: map[string]any{
					"ocrPluginType": consts.PluginTypeExecute,
				},
				ReturnVal: &execLatestOCRConfig,
			},
			{
				ReadName:  consts.MethodNameOffRampGetStaticConfig,
				Params:    map[string]any{},
				ReturnVal: &staticConfig,
			},
			{
				ReadName:  consts.MethodNameOffRampGetDynamicConfig,
				Params:    map[string]any{},
				ReturnVal: &dynamicConfig,
			},
		},
		consts.ContractNameRMNProxy: {{
			ReadName:  consts.MethodNameGetARM,
			Params:    map[string]any{},
			ReturnVal: &rmnRemoteAddress,
		}},
		consts.ContractNameRMNRemote: {{
			ReadName:  consts.MethodNameGetCursedSubjects,
			Params:    map[string]any{},
			ReturnVal: &cursedSubjects,
		}},
	}

	// Get source chain config requests and append them to requests
	standardOffRampRequestCount := len(requests[consts.ContractNameOffRamp])
	sourceChainConfigRequests := prepareSourceChainQueries(sourceChainSelectors)
	if len(sourceChainConfigRequests) > 0 {
		requests[consts.ContractNameOffRamp] =
			append(requests[consts.ContractNameOffRamp], sourceChainConfigRequests...)
	}
	return requests, standardOffRampRequestCount
}

func prepareSourceChainQueries(sourceChains []cciptypes.ChainSelector) []types.BatchRead {
	sourceConfigQueries := make([]types.BatchRead, 0, len(sourceChains))
	for _, chain := range sourceChains {
		sourceConfigQueries = append(sourceConfigQueries, types.BatchRead{
			ReadName: consts.MethodNameGetSourceChainConfig,
			Params: map[string]any{
				"sourceChainSelector": chain,
			},
			ReturnVal: new(cciptypes.SourceChainConfig),
		})
	}
	return sourceConfigQueries
}

func prepareSourceChainRequest(
	destChainSelector cciptypes.ChainSelector,
) contractreader.ExtendedBatchGetLatestValuesRequest {
	var (
		onRampDynamicConfig  cciptypes.GetOnRampDynamicConfigResponse
		onRampDestConfig     cciptypes.OnRampDestChainConfig
		wrappedNativeAddress []byte
	)

	return contractreader.ExtendedBatchGetLatestValuesRequest{
		consts.ContractNameOnRamp: {
			{
				ReadName:  consts.MethodNameOnRampGetDynamicConfig,
				Params:    map[string]any{},
				ReturnVal: &onRampDynamicConfig,
			},
			{
				ReadName: consts.MethodNameOnRampGetDestChainConfig,
				Params: map[string]any{
					destChainSelectorKey: destChainSelector,
				},
				ReturnVal: &onRampDestConfig,
			},
		},
		consts.ContractNameRouter: {
			{
				ReadName:  consts.MethodNameRouterGetWrappedNative,
				Params:    map[string]any{},
				ReturnVal: &wrappedNativeAddress,
			},
		},
	}
}
func (l *DefaultAccessor) GetChainFeeComponents(ctx context.Context) (cciptypes.ChainFeeComponents, error) {
	fc, err := l.contractWriter.GetFeeComponents(ctx)
	if err != nil {
		return cciptypes.ChainFeeComponents{}, fmt.Errorf("get fee components: %w", err)
	}

	return cciptypes.ChainFeeComponents{
		ExecutionFee:        fc.ExecutionFee,
		DataAvailabilityFee: fc.DataAvailabilityFee,
	}, nil
}

func (l *DefaultAccessor) Sync(
	ctx context.Context,
	contractName string,
	contractAddress cciptypes.UnknownAddress,
) error {
	addressStr, err := l.addrCodec.AddressBytesToString(contractAddress, l.chainSelector)
	if err != nil {
		return fmt.Errorf("unable to convert address bytes to string: %w, address: %v", err, contractAddress)
	}

	contract := types.BoundContract{
		Address: addressStr,
		Name:    contractName,
	}

	l.lggr.Debugw("Binding contract", "contractName", contractName, "address", addressStr)

	// Bind the contract address to the reader.
	// If the same address exists -> no-op
	// If the address is changed -> updates the address, overwrites the existing one
	// If the contract not bound -> binds to the new address
	if err := l.contractReader.Bind(ctx, []types.BoundContract{contract}); err != nil {
		return fmt.Errorf("unable to bind %s %s for chain %d: %w", contractName, addressStr, l.chainSelector, err)
	}

	return nil
}

func (l *DefaultAccessor) MsgsBetweenSeqNums(
	ctx context.Context,
	destChainSelector cciptypes.ChainSelector,
	seqNumRange cciptypes.SeqNumRange,
) ([]cciptypes.Message, error) {
	lggr := logutil.WithContextValues(ctx, l.lggr)
	lggr = logger.With(lggr, logutil.FieldDestChain, destChainSelector, logutil.FieldSeqNumRange, seqNumRange.String())

	seq, err := l.contractReader.ExtendedQueryKey(
		ctx,
		consts.ContractNameOnRamp,
		query.KeyFilter{
			Key: consts.EventNameCCIPMessageSent,
			Expressions: []query.Expression{
				query.Comparator(consts.EventAttributeDestChain, primitives.ValueComparator{
					Value:    destChainSelector,
					Operator: primitives.Eq,
				}),
				query.Comparator(consts.EventAttributeSequenceNumber, primitives.ValueComparator{
					Value:    seqNumRange.Start(),
					Operator: primitives.Gte,
				}, primitives.ValueComparator{
					Value:    seqNumRange.End(),
					Operator: primitives.Lte,
				}),
				query.Confidence(primitives.Finalized),
			},
		},
		query.LimitAndSort{
			SortBy: []query.SortBy{
				query.NewSortBySequence(query.Asc),
			},
			Limit: query.Limit{
				Count: uint64(seqNumRange.End() - seqNumRange.Start() + 1),
			},
		},
		&cciptypes.SendRequestedEvent{},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query onRamp: %w", err)
	}

	lggr.Infow(MsgQueriedMessages,
		"numMsgs", len(seq),
		logutil.FieldSourceChain, l.chainSelector,
		logutil.FieldSeqNumRange, seqNumRange.String(),
	)

	onRampAddress, err := l.GetContractAddress(consts.ContractNameOnRamp)
	if err != nil {
		return nil, fmt.Errorf("failed to get onRamp contract address: %w", err)
	}

	msgs := make([]cciptypes.Message, 0)
	for _, item := range seq {
		msg, ok := item.Data.(*cciptypes.SendRequestedEvent)
		if !ok {
			return nil, fmt.Errorf("failed to cast %v to Message", item.Data)
		}

		if err := ValidateSendRequestedEvent(msg, l.chainSelector, destChainSelector, seqNumRange); err != nil {
			lggr.Errorw("validate send requested event", "err", err, "message", msg)
			continue
		}

		msg.Message.Header.OnRamp = onRampAddress

		// Populate TxHash from Sequence item
		if len(item.TxHash) > 0 {
			msg.Message.Header.TxHash = hexutil.Encode(item.TxHash)
		}

		msgs = append(msgs, msg.Message)
	}

	// Ensure messages are ordered by seqNum, even if duplicate or shifted log indexes reorder the logs.
	slices.SortStableFunc(msgs, func(a, b cciptypes.Message) int {
		return cmp.Compare(a.Header.SequenceNumber, b.Header.SequenceNumber)
	})

	msgsWithoutDataField := make([]cciptypes.Message, len(msgs))
	for i, msg := range msgs {
		msgsWithoutDataField[i] = msg.CopyWithoutData()
	}

	lggr.Infow("decoded message IDs between sequence numbers",
		"seqNum.MsgID", slicelib.Map(msgsWithoutDataField, func(m cciptypes.Message) string {
			return fmt.Sprintf("%d.%d", m.Header.SequenceNumber, m.Header.MessageID)
		}),
		logutil.FieldSourceChain, l.chainSelector,
		logutil.FieldSeqNumRange, seqNumRange.String(),
	)

	return msgs, nil
}

func (l *DefaultAccessor) LatestMessageTo(
	ctx context.Context,
	destChainSelector cciptypes.ChainSelector,
) (cciptypes.SeqNum, error) {
	lggr := logger.With(l.lggr, logutil.FieldDestChain, destChainSelector)

	seq, err := l.contractReader.ExtendedQueryKey(
		ctx,
		consts.ContractNameOnRamp,
		query.KeyFilter{
			Key: consts.EventNameCCIPMessageSent,
			Expressions: []query.Expression{
				query.Comparator(consts.EventAttributeDestChain, primitives.ValueComparator{
					Value:    destChainSelector,
					Operator: primitives.Eq,
				}),
				query.Confidence(primitives.Finalized),
			},
		},
		query.LimitAndSort{
			SortBy: []query.SortBy{
				query.NewSortBySequence(query.Desc),
			},
			Limit: query.Limit{Count: 1},
		},
		&cciptypes.SendRequestedEvent{},
	)
	if err != nil {
		return 0, fmt.Errorf("failed to query onRamp: %w", err)
	}

	lggr.Debugw("queried latest message from source",
		"numMsgs", len(seq),
		logutil.FieldSourceChain, l.chainSelector,
		logutil.FieldDestChain, destChainSelector,
	)
	if len(seq) > 1 {
		return 0, fmt.Errorf("more than one message found for the latest message query")
	}
	if len(seq) == 0 {
		return 0, nil
	}

	item := seq[0]
	msg, ok := item.Data.(*cciptypes.SendRequestedEvent)
	if !ok {
		return 0, fmt.Errorf("failed to cast %v to SendRequestedEvent", item.Data)
	}

	if err := ValidateSendRequestedEvent(msg, l.chainSelector, destChainSelector,
		cciptypes.NewSeqNumRange(msg.Message.Header.SequenceNumber, msg.Message.Header.SequenceNumber)); err != nil {
		return 0, fmt.Errorf("message invalid msg %v: %w", msg, err)
	}

	return msg.SequenceNumber, nil
}

func (l *DefaultAccessor) GetExpectedNextSequenceNumber(
	ctx context.Context,
	destChainSelector cciptypes.ChainSelector,
) (cciptypes.SeqNum, error) {
	lggr := logger.With(l.lggr, logutil.FieldDestChain, destChainSelector)
	var expectedNextSequenceNumber uint64
	err := l.contractReader.ExtendedGetLatestValue(
		ctx,
		consts.ContractNameOnRamp,
		consts.MethodNameGetExpectedNextSequenceNumber,
		primitives.Unconfirmed,
		map[string]any{
			destChainSelectorKey: destChainSelector,
		},
		&expectedNextSequenceNumber,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to get expected next sequence number from onramp, source chain: %d, dest chain: %d: %w",
			l.chainSelector, destChainSelector, err)
	}

	if expectedNextSequenceNumber == 0 {
		return 0, fmt.Errorf("the returned expected next sequence num is 0, source chain: %d, dest chain: %d",
			l.chainSelector, destChainSelector)
	}

	lggr.Debugw("fetched expected next sequence number",
		"expectedNextSequenceNumber", cciptypes.SeqNum(expectedNextSequenceNumber).String(),
	)
	return cciptypes.SeqNum(expectedNextSequenceNumber), nil
}

func (l *DefaultAccessor) GetTokenPriceUSD(
	ctx context.Context,
	tokenAddress cciptypes.UnknownAddress,
) (cciptypes.TimestampedUnixBig, error) {
	var update cciptypes.TimestampedUnixBig
	err := l.contractReader.ExtendedGetLatestValue(
		ctx,
		consts.ContractNameFeeQuoter,
		consts.MethodNameFeeQuoterGetTokenPrice,
		primitives.Unconfirmed,
		map[string]any{
			"token": tokenAddress,
		},
		&update,
	)
	if err != nil {
		return cciptypes.TimestampedUnixBig{},
			fmt.Errorf("failed to get token price from fee quoter for token %s: %w", tokenAddress.String(), err)
	}
	return update, nil
}

func (l *DefaultAccessor) GetFeeQuoterDestChainConfig(
	ctx context.Context,
	dest cciptypes.ChainSelector,
) (cciptypes.FeeQuoterDestChainConfig, error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

func (l *DefaultAccessor) CommitReportsGTETimestamp(
	ctx context.Context,
	ts time.Time,
	confidence primitives.ConfidenceLevel,
	limit int,
) ([]cciptypes.CommitPluginReportWithMeta, error) {
	lggr := logutil.WithContextValues(ctx, l.lggr)
	lggr = logger.With(lggr, "ts", ts, "confidence", confidence, "limit", limit)

	internalLimit := limit * 2
	iter, err := l.contractReader.ExtendedQueryKey(
		ctx,
		consts.ContractNameOffRamp,
		query.KeyFilter{
			Key: consts.EventNameCommitReportAccepted,
			Expressions: []query.Expression{
				query.Timestamp(uint64(ts.Unix()), primitives.Gte),
				// We don't need to wait for the commit report accepted event to be finalized
				// before we can start optimistically processing it.
				query.Confidence(confidence),
			},
		},
		query.LimitAndSort{
			SortBy: []query.SortBy{query.NewSortBySequence(query.Asc)},
			Limit: query.Limit{
				Count: uint64(internalLimit),
			},
		},
		&cciptypes.CommitReportAcceptedEvent{},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query offRamp: %w", err)
	}

	lggr.Debugw("queried commit reports", "numReports", len(iter), "internalLimit", internalLimit)

	reports := l.processCommitReports(lggr, iter, ts, limit)
	return reports, nil
}

func (l *DefaultAccessor) ExecutedMessages(
	ctx context.Context,
	rangesPerChain map[cciptypes.ChainSelector][]cciptypes.SeqNumRange,
	confidence primitives.ConfidenceLevel,
) (map[cciptypes.ChainSelector][]cciptypes.SeqNum, error) {
	lggr := logutil.WithContextValues(ctx, l.lggr)
	lggr = logger.With(lggr, "confidence", confidence, "rangesPerChain", rangesPerChain)

	// trim empty ranges from rangesPerChain
	// otherwise we may get SQL errors from the chainreader.
	nonEmptyRangesPerChain := make(map[cciptypes.ChainSelector][]cciptypes.SeqNumRange)
	for chain, ranges := range rangesPerChain {
		if len(ranges) > 0 {
			nonEmptyRangesPerChain[chain] = ranges
		}
	}

	dataTyp := cciptypes.ExecutionStateChangedEvent{}
	keyFilter, countSqNrs := createExecutedMessagesKeyFilter(nonEmptyRangesPerChain, confidence)
	if countSqNrs == 0 {
		lggr.Debugw("no sequence numbers to query", "nonEmptyRangesPerChain", nonEmptyRangesPerChain)
		return nil, nil
	}
	iter, err := l.contractReader.ExtendedQueryKey(
		ctx,
		consts.ContractNameOffRamp,
		keyFilter,
		query.LimitAndSort{
			SortBy: []query.SortBy{query.NewSortBySequence(query.Asc)},
			Limit: query.Limit{
				Count: countSqNrs,
			},
		},
		&dataTyp,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query offRamp: %w", err)
	}

	executed := make(map[cciptypes.ChainSelector][]cciptypes.SeqNum)
	for _, item := range iter {
		stateChange, ok := item.Data.(*cciptypes.ExecutionStateChangedEvent)
		if !ok {
			return nil, fmt.Errorf("failed to cast %T to ExecutionStateChangedEvent", item.Data)
		}

		if err := validateExecutionStateChangedEvent(stateChange, nonEmptyRangesPerChain); err != nil {
			lggr.Errorw("validate execution state changed event",
				"err", err, "stateChange", stateChange)
			continue
		}

		executed[stateChange.SourceChainSelector] =
			append(executed[stateChange.SourceChainSelector], stateChange.SequenceNumber)
	}

	lggr.Debugw("decoded executed message sequence numbers", "executed", executed)
	return executed, nil
}

func createExecutedMessagesKeyFilter(
	rangesPerChain map[cciptypes.ChainSelector][]cciptypes.SeqNumRange,
	confidence primitives.ConfidenceLevel) (query.KeyFilter, uint64) {

	var chainExpressions []query.Expression
	var countSqNrs uint64
	// final query should look like
	// (chainA && (sqRange1 || sqRange2 || ...)) || (chainB && (sqRange1 || sqRange2 || ...))
	sortedChains := slices.Sorted(maps.Keys(rangesPerChain))
	for _, srcChain := range sortedChains {
		seqNumRanges := rangesPerChain[srcChain]
		var seqRangeExpressions []query.Expression
		for _, seqNrRange := range seqNumRanges {
			expr := query.Comparator(consts.EventAttributeSequenceNumber,
				primitives.ValueComparator{
					Value:    seqNrRange.Start(),
					Operator: primitives.Gte,
				},
				primitives.ValueComparator{
					Value:    seqNrRange.End(),
					Operator: primitives.Lte,
				})
			seqRangeExpressions = append(seqRangeExpressions, expr)
			countSqNrs += uint64(seqNrRange.End() - seqNrRange.Start() + 1)
		}
		combinedSeqNrs := query.Or(seqRangeExpressions...)

		chainExpressions = append(chainExpressions, query.And(
			combinedSeqNrs,
			query.Comparator(consts.EventAttributeSourceChain, primitives.ValueComparator{
				Value:    srcChain,
				Operator: primitives.Eq,
			}),
		))
	}
	extendedQuery := query.Or(chainExpressions...)

	keyFilter := query.KeyFilter{
		Key: consts.EventNameExecutionStateChanged,
		Expressions: []query.Expression{
			extendedQuery,
			// We don't need to wait for an execute state changed event to be finalized
			// before we optimistically mark a message as executed.
			query.Comparator(consts.EventAttributeState, primitives.ValueComparator{
				Value:    0, // > 0 corresponds to:  IN_PROGRESS, SUCCESS, FAILURE
				Operator: primitives.Gt,
			}),
			query.Confidence(confidence),
		},
	}
	return keyFilter, countSqNrs
}

func (l *DefaultAccessor) NextSeqNum(
	ctx context.Context,
	sources []cciptypes.ChainSelector,
) (seqNum map[cciptypes.ChainSelector]cciptypes.SeqNum, err error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

func (l *DefaultAccessor) Nonces(
	ctx context.Context,
	addressesByChain map[cciptypes.ChainSelector][]cciptypes.UnknownEncodedAddress,
) (map[cciptypes.ChainSelector]map[string]uint64, error) {
	lggr := logutil.WithContextValues(ctx, l.lggr)

	// sort the input to ensure deterministic results
	sortedChains := slices.Sorted(maps.Keys(addressesByChain))

	// create the structure that will contain our result
	res := make(map[cciptypes.ChainSelector]map[string]uint64)
	var addressCount int
	for _, addresses := range addressesByChain {
		addressCount += len(addresses)
	}

	contractInput, responses, err := prepareNoncesInput(
		lggr,
		addressesByChain,
		addressCount,
		sortedChains,
		l.addrCodec,
	)
	if err != nil {
		return nil, err
	}

	request := contractreader.ExtendedBatchGetLatestValuesRequest{
		consts.ContractNameNonceManager: contractInput,
	}

	batchResult, _, err := l.contractReader.ExtendedBatchGetLatestValues(
		ctx,
		request,
		false,
	)
	if err != nil {
		return nil, fmt.Errorf("batch get nonces failed: %w", err)
	}

	// Process results, we range over batchResults, but there should only be result for nonce manager
	for _, results := range batchResult {
		if len(results) != len(responses) {
			lggr.Errorw(MsgUnexpectedNumNonces,
				"expected", len(responses), "got", len(results))
			continue
		}
		for i, readResult := range results {
			key := responses[i]

			returnVal, err := readResult.GetResult()
			if err != nil {
				lggr.Errorw("failed to get nonce for address", "address", key.address, "err", err)
				continue
			}

			val, ok := returnVal.(*uint64)
			if !ok || val == nil {
				lggr.Errorw(MsgInvalidNonceValue, "address", key.address)
				continue
			}
			if _, ok := res[key.chain]; !ok {
				res[key.chain] = make(map[string]uint64)
			}
			res[key.chain][key.address] = *val
		}
	}

	return res, nil
}

type chainAddressNonce struct {
	chain    cciptypes.ChainSelector
	address  string
	response uint64
}

func prepareNoncesInput(
	lggr logger.Logger,
	addressesByChain map[cciptypes.ChainSelector][]cciptypes.UnknownEncodedAddress,
	addressCount int,
	sortedChains []cciptypes.ChainSelector,
	addrCodec cciptypes.AddressCodec,
) ([]types.BatchRead, []chainAddressNonce, error) {
	contractInput := make([]types.BatchRead, addressCount)
	responses := make([]chainAddressNonce, addressCount)
	var counter int
	for _, chain := range sortedChains {
		addresses := addressesByChain[chain]
		// no addresses on this chain, no need to make requests
		if len(addresses) == 0 {
			continue
		}
		for _, address := range addresses {
			lggr.Infow("getting nonce for address",
				"address", address, logutil.FieldSourceChain, chain)

			sender, err := addrCodec.AddressStringToBytes(string(address), chain)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to convert address %s to bytes: %w", address, err)
			}
			// TODO: evm only, need to make chain agnostic.
			// pad the sender slice to 32 bytes from the left
			sender = slicelib.LeftPadBytes(sender, 32)
			contractInput[counter] = types.BatchRead{
				ReadName: consts.MethodNameGetInboundNonce,
				Params: map[string]any{
					"sourceChainSelector": chain,
					"sender":              sender,
				},
				ReturnVal: &responses[counter].response,
			}
			responses[counter] = chainAddressNonce{chain: chain, address: string(address)}
			counter++
		}
	}
	return contractInput, responses, nil
}

func (l *DefaultAccessor) GetChainFeePriceUpdate(
	ctx context.Context,
	selectors []cciptypes.ChainSelector,
) (map[cciptypes.ChainSelector]cciptypes.TimestampedUnixBig, error) {
	lggr := logutil.WithContextValues(ctx, l.lggr)
	lggr = logger.With(lggr, "requestedSelectors", selectors)

	// 1. Build Batch Request
	contractBatch := make([]types.BatchRead, 0, len(selectors))
	for _, chain := range selectors {
		contractBatch = append(contractBatch, types.BatchRead{
			ReadName: consts.MethodNameGetFeePriceUpdate,
			Params: map[string]any{
				// That actually means that this selector is a source chain for the destChain
				destChainSelectorKey: chain,
			},
			// Pass a new pointer directly for type inference by the reader
			ReturnVal: new(cciptypes.TimestampedUnixBig),
		})
	}

	// 2. Execute Batch Request
	batchResult, _, err := l.contractReader.ExtendedBatchGetLatestValues(
		ctx,
		contractreader.ExtendedBatchGetLatestValuesRequest{
			consts.ContractNameFeeQuoter: contractBatch,
		},
		false, // Don't allow stale reads for fee updates
	)

	if err != nil {
		lggr.Errorw("failed to batch get chain fee price updates", "err", err)
		return make(map[cciptypes.ChainSelector]cciptypes.TimestampedUnixBig), nil // Return a new empty map
	}

	// 3. Find FeeQuoter Results
	var feeQuoterResults []types.BatchReadResult
	found := false
	for contract, results := range batchResult {
		if contract.Name == consts.ContractNameFeeQuoter {
			feeQuoterResults = results
			found = true
			break // Found the results, exit loop
		}
	}

	if !found {
		lggr.Errorw("FeeQuoter results missing from batch response")
		return make(map[cciptypes.ChainSelector]cciptypes.TimestampedUnixBig), nil // Return a new empty map
	}

	if len(feeQuoterResults) != len(selectors) {
		lggr.Errorw("Mismatch between requested selectors and results count",
			"selectors", len(selectors),
			"results", len(feeQuoterResults))
		// Continue processing the results we did get, but this might indicate an issue
	}

	// 4. Process Results using helper
	updates := l.processFeePriceUpdateResults(lggr, selectors, feeQuoterResults)
	lggr.Debugw("updated fee price updates", "updates", updates)
	return updates, nil
}

// processFeePriceUpdateResults iterates through batch results, validates them,
// and returns a new feeUpdates map.
func (l *DefaultAccessor) processFeePriceUpdateResults(
	lggr logger.Logger,
	selectors []cciptypes.ChainSelector,
	results []types.BatchReadResult,
) map[cciptypes.ChainSelector]cciptypes.TimestampedUnixBig {
	feeUpdates := make(map[cciptypes.ChainSelector]cciptypes.TimestampedUnixBig)

	for i, chain := range selectors {
		if i >= len(results) {
			// Log error if we have fewer results than requested selectors
			lggr.Errorw("Skipping selector due to missing result",
				"selectorIndex", i,
				logutil.FieldSourceChain, chain,
				"lenFeeQuoterResults", len(results))
			continue
		}

		readResult := results[i]
		val, err := readResult.GetResult()
		if err != nil {
			lggr.Warnw("failed to get chain fee price update from batch result",
				logutil.FieldSourceChain, chain,
				"err", err)
			continue
		}

		// Type assert the result
		update, ok := val.(*cciptypes.TimestampedUnixBig)
		if !ok || update == nil {
			lggr.Warnw("Invalid type or nil value received for chain fee price update",
				logutil.FieldSourceChain, chain,
				"type", fmt.Sprintf("%T", val),
				"ok", ok)
			continue
		}

		// Check if the update is empty
		if update.Timestamp == 0 || update.Value == nil {
			lggr.Debugw("chain fee price update is empty",
				logutil.FieldSourceChain, chain,
				"update", update)
			continue
		}

		// Add valid update to the map
		feeUpdates[chain] = *update
	}

	return feeUpdates
}

func (l *DefaultAccessor) GetLatestPriceSeqNr(ctx context.Context) (cciptypes.SeqNum, error) {
	var latestSeqNr uint64
	err := l.contractReader.ExtendedGetLatestValue(
		ctx,
		consts.ContractNameOffRamp,
		consts.MethodNameGetLatestPriceSequenceNumber,
		primitives.Unconfirmed,
		map[string]any{},
		&latestSeqNr,
	)
	if err != nil {
		return 0, fmt.Errorf("get latest price sequence number: %w", err)
	}
	return cciptypes.SeqNum(latestSeqNr), nil
}

func (l *DefaultAccessor) GetOffRampConfigDigest(ctx context.Context, pluginType uint8) ([32]byte, error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

func (l *DefaultAccessor) GetOffRampSourceChainsConfig(
	ctx context.Context,
	sourceChains []cciptypes.ChainSelector,
) (map[cciptypes.ChainSelector]cciptypes.SourceChainConfig, error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

func (l *DefaultAccessor) GetRMNRemoteConfig(ctx context.Context) (cciptypes.RemoteConfig, error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

func (l *DefaultAccessor) GetRMNCurseInfo(ctx context.Context) (cciptypes.CurseInfo, error) {
	// TODO(NONEVM-1865): implement
	panic("implement me")
}

// processCommitReports decodes the commit reports from the query results
// and returns the ones that can be properly parsed and validated.
func (l *DefaultAccessor) processCommitReports(
	lggr logger.Logger, iter []types.Sequence, ts time.Time, limit int,
) []cciptypes.CommitPluginReportWithMeta {
	reports := make([]cciptypes.CommitPluginReportWithMeta, 0)
	for _, item := range iter {
		ev, err := validateCommitReportAcceptedEvent(item, ts)
		if err != nil {
			lggr.Errorw("validate commit report accepted event", "err", err, "ev", item.Data)
			continue
		}

		lggr.Debugw("processing commit report", "report", ev, "item", item)

		isBlessed := make(map[cciptypes.Bytes32]bool, len(ev.BlessedMerkleRoots))
		for _, mr := range ev.BlessedMerkleRoots {
			isBlessed[mr.MerkleRoot] = true
		}
		allMerkleRoots := append(ev.BlessedMerkleRoots, ev.UnblessedMerkleRoots...)
		blessedMerkleRoots, unblessedMerkleRoots := l.processMerkleRoots(allMerkleRoots, isBlessed)

		priceUpdates, err := l.processPriceUpdates(ev.PriceUpdates)
		if err != nil {
			lggr.Errorw("failed to process price updates", "err", err, "priceUpdates", ev.PriceUpdates)
			continue
		}

		blockNum, err := strconv.ParseUint(item.Head.Height, 10, 64)
		if err != nil {
			lggr.Errorw("failed to parse block number", "blockNum", item.Head.Height, "err", err)
			continue
		}

		reports = append(reports, cciptypes.CommitPluginReportWithMeta{
			Report: cciptypes.CommitPluginReport{
				BlessedMerkleRoots:   blessedMerkleRoots,
				UnblessedMerkleRoots: unblessedMerkleRoots,
				PriceUpdates:         priceUpdates,
			},
			Timestamp: time.Unix(int64(item.Timestamp), 0),
			BlockNum:  blockNum,
		})
	}

	lggr.Debugw("decoded commit reports", "reports", reports)

	if len(reports) < limit {
		return reports
	}
	lggr.Errorw("too many commit reports received, commit report results are truncated",
		"numTruncatedReports", len(reports)-limit)
	for l := limit; l < len(reports); l++ {
		if !reports[l].Report.HasNoRoots() {
			lggr.Warnw("dropping merkle root commit report which doesn't fit in limit", "report", reports[l])
		}
	}
	return reports[:limit]
}

func (l *DefaultAccessor) processMerkleRoots(
	allMerkleRoots []cciptypes.MerkleRoot, isBlessed map[cciptypes.Bytes32]bool,
) (blessedMerkleRoots []cciptypes.MerkleRootChain, unblessedMerkleRoots []cciptypes.MerkleRootChain) {
	blessedMerkleRoots = make([]cciptypes.MerkleRootChain, 0, len(isBlessed))
	unblessedMerkleRoots = make([]cciptypes.MerkleRootChain, 0, len(allMerkleRoots)-len(isBlessed))
	for _, mr := range allMerkleRoots {
		mrc := cciptypes.MerkleRootChain{
			ChainSel:      cciptypes.ChainSelector(mr.SourceChainSelector),
			OnRampAddress: mr.OnRampAddress,
			SeqNumsRange: cciptypes.NewSeqNumRange(
				cciptypes.SeqNum(mr.MinSeqNr),
				cciptypes.SeqNum(mr.MaxSeqNr),
			),
			MerkleRoot: mr.MerkleRoot,
		}
		if isBlessed[mr.MerkleRoot] {
			blessedMerkleRoots = append(blessedMerkleRoots, mrc)
		} else {
			unblessedMerkleRoots = append(unblessedMerkleRoots, mrc)
		}
	}
	return blessedMerkleRoots, unblessedMerkleRoots
}

func (l *DefaultAccessor) processPriceUpdates(priceUpdates cciptypes.AccessorPriceUpdates) (
	cciptypes.PriceUpdates, error) {
	lggr := l.lggr
	updates := cciptypes.PriceUpdates{
		TokenPriceUpdates: make([]cciptypes.TokenPrice, 0),
		GasPriceUpdates:   make([]cciptypes.GasPriceChain, 0),
	}

	for _, tokenPriceUpdate := range priceUpdates.TokenPriceUpdates {
		sourceTokenAddrStr, err := l.addrCodec.AddressBytesToString(tokenPriceUpdate.SourceToken, l.chainSelector)
		if err != nil {
			lggr.Errorw("failed to convert source token address to string", "err", err)
			return updates, err
		}
		updates.TokenPriceUpdates = append(updates.TokenPriceUpdates, cciptypes.TokenPrice{
			TokenID: cciptypes.UnknownEncodedAddress(sourceTokenAddrStr),
			Price:   cciptypes.NewBigInt(tokenPriceUpdate.UsdPerToken),
		})
	}

	for _, gasPriceUpdate := range priceUpdates.GasPriceUpdates {
		updates.GasPriceUpdates = append(updates.GasPriceUpdates, cciptypes.GasPriceChain{
			ChainSel: cciptypes.ChainSelector(gasPriceUpdate.DestChainSelector),
			GasPrice: cciptypes.NewBigInt(gasPriceUpdate.UsdPerUnitGas),
		})
	}

	return updates, nil
}

func (l *DefaultAccessor) MessagesByTokenID(
	ctx context.Context,
	source, dest cciptypes.ChainSelector,
	tokens map[cciptypes.MessageTokenID]cciptypes.RampTokenAmount,
) (map[cciptypes.MessageTokenID]cciptypes.Bytes, error) {
	//TODO implement me
	panic("implement me")
}
