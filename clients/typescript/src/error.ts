import type { Failure, FailureCode, Way } from "./api.ts";

/**
 * What went wrong when webb was asked. It has what the API says of a
 * [failure](https://github.com/gotry-io/webb/blob/main/docs/design/api.md#errors), under the same names.
 */
export class WebbError extends Error implements Failure {
  static {
    this.prototype.name = "WebbError";
  }

  /**
   * What went wrong, for programs: a code of the API, or one of the library's own. `no_answer` is when no webb server
   * answers at the address, `answer_lost` when one does and its answer to this request did not come, and
   * `not_from_webb` when a webhook has no valid signature.
   */
  declare readonly code: FailureCode | "no_answer" | "answer_lost" | "not_from_webb";
  /** The status of the page that could not be read, when it gave one */
  declare readonly status?: number;
  /** The time that the page's site asks to be left alone until */
  declare readonly retry_at?: string;
  /** Where `proxy` is a list, those that were tried */
  declare readonly ways?: Way[];
  /** The status of webb's answer. There is none when nothing answered */
  declare readonly webbStatus?: number;
  /** After how many seconds webb is to be asked again, when it said so */
  declare readonly retryAfter?: number;

  constructor(failure: Failure, more: { webbStatus?: number; retryAfter?: number; cause?: unknown } = {}) {
    const { cause, ...rest } = more;
    super(failure.message, cause === undefined ? undefined : { cause });
    Object.assign(this, failure, rest); // whatever a later server says of a failure too
  }
}
