// Plain-language labels for the service's codes (lib/errorhandler).
export const codeLabels: Record<string, string> = {
  'MES-PLC-001': 'malformed JSON',
  'MES-PLC-002': 'missing field',
  'MES-PLC-003': 'wrong type',
  'MES-PLC-004': 'negative quantity',
  'MES-PLC-005': 'bad timestamp',
  'MES-PLC-006': 'unknown event type',
  'MES-PLC-008': 'duplicate conflict',
  'MES-PLC-009': 'unstorable value (NUL or over-long id)',
  'MES-PLC-010': 'unknown part number',
  'MES-PLC-011': 'unknown customer',
  'MES-PLC-012': 'unknown component',
  'MES-PLC-101': 'machine_id missing',
  'MES-PLC-102': 'part differs from order',
  'MES-PLC-103': 'customer differs from order',
  'MES-PLC-104': 'cycle time mismatch',
  'MES-DB-001': 'database unavailable',
}

/** Codes below 100 reject the line; 1xx are accepted with a flag. */
export const isHardCode = (code: string) => code.startsWith('MES-PLC-') && Number(code.slice(-3)) < 100
