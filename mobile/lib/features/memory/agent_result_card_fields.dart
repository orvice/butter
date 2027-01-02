import 'package:flutter/material.dart';

import '../../core/cells.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../agents/agent_draft.dart';
import 'agent_result_cards.dart';
import 'segment_label.dart';

class AgentResultCardFields extends StatelessWidget {
  const AgentResultCardFields({
    super.key,
    required this.agent,
    required this.values,
    required this.enabled,
    required this.onChanged,
  });

  final Agent agent;
  final AgentResultCardsFormValues values;
  final bool enabled;
  final VoidCallback onChanged;

  @override
  Widget build(BuildContext context) {
    if (!supportsResultCards(agent)) return const SizedBox.shrink();
    final unknownGen = agent.hasConfig() && agent.config.hasResultCards()
        ? unknownEnum(agent.config.resultCards, 1)
        : null;
    final unknownPres = agent.hasConfig() && agent.config.hasResultCards()
        ? unknownEnum(agent.config.resultCards, 2)
        : null;
    if (unknownGen != null || unknownPres != null) {
      return const Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionTitle('Result cards'),
          Note(
            'This agent uses a Card Policy value this app does not edit. It is kept unchanged on save.',
          ),
        ],
      );
    }
    void set(void Function(AgentResultCardsFormValues v) fn) {
      fn(values);
      onChanged();
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SectionTitle('Result cards'),
        const Note(
          'Card Policy narrows what child agents may render via render_ui. Presentation is a hint only.',
        ),
        const SizedBox(height: 8),
        SegmentedButton<CardGenerationChoice>(
          segments: const [
            ButtonSegment(
              value: CardGenerationChoice.allowed,
              label: SegmentLabel('Allowed'),
            ),
            ButtonSegment(
              value: CardGenerationChoice.off,
              label: SegmentLabel('Disabled'),
            ),
          ],
          selected: {values.generation},
          showSelectedIcon: false,
          onSelectionChanged: enabled
              ? (s) => set((v) => v.generation = s.first)
              : null,
        ),
        const SectionTitle('Card presentation'),
        SegmentedButton<CardPresentationChoice>(
          segments: const [
            ButtonSegment(
              value: CardPresentationChoice.inherit,
              label: SegmentLabel('Inherit'),
            ),
            ButtonSegment(
              value: CardPresentationChoice.auto,
              label: SegmentLabel('Auto'),
            ),
            ButtonSegment(
              value: CardPresentationChoice.preferred,
              label: SegmentLabel('Preferred'),
            ),
          ],
          selected: {values.presentation},
          showSelectedIcon: false,
          onSelectionChanged: enabled
              ? (s) => set((v) => v.presentation = s.first)
              : null,
        ),
      ],
    );
  }
}
