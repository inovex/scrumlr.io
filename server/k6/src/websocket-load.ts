import { check, fail, sleep } from "k6";
import exec from "k6/execution";
import http from "k6/http";
import { Counter, Trend } from "k6/metrics";
import type { Options } from "k6/options";
import { WebSocket } from "k6/websockets";
import { AuthClient } from "./api/auth/api.ts";
import { BoardClient } from "./api/board/api.ts";
import type { CreateBoardRequest } from "./api/board/requests.ts";
import { ColumnClient } from "./api/column/api.ts";
import { BASE_URL } from "./options.ts";
import type { Note } from "./types/note.ts";
import type { Reaction, ReactionType } from "./types/reaction.ts";

/**
 * Websocket load test.
 *
 * Many virtual users join the same board, keep a websocket to the board open and create notes
 * and reactions. Every user measures how long it takes until the events of these actions arrive
 * on its websocket and whether events got lost.
 *
 * The test only relies on the public api, so it can be used to compare different versions
 * of the backend.
 */

/** Number of virtual users on the board. */
const VUS = Number(__ENV.VUS || 50);
/** Seconds over which the users join the board. */
const RAMP_UP = Number(__ENV.RAMP_UP || 30);
/** Seconds the test continues after all users joined. */
const DURATION = Number(__ENV.DURATION || 120);
/** Average seconds between two actions of a user. */
const ACTION_INTERVAL = Number(__ENV.ACTION_INTERVAL || 5);
/** Share of the actions that add a reaction instead of creating a note. */
const REACTION_RATIO = Number(__ENV.REACTION_RATIO || 0.5);
/** Seconds a user waits before it reconnects a closed websocket. The frontend uses 5 seconds. */
const RECONNECT_DELAY = Number(__ENV.RECONNECT_DELAY || 5);
/** Seconds a user waits for outstanding events after its last action. */
const GRACE_PERIOD = Number(__ENV.GRACE_PERIOD || 10);

const NOTE_PREFIX = "ws-load";
const REACTION_TYPES: ReactionType[] = ["thinking", "heart", "like", "dislike", "joy", "celebration", "poop"];
/** Close codes after which the frontend does not reconnect. */
const NORMAL_CLOSE_CODES = [1000, 1001, 1005];

/** Time between the creation of a note and the arrival of its NOTES_UPDATED event at a user. */
const noteEventLatency = new Trend("ws_note_event_latency", true);
/** Time between adding a reaction and the arrival of its REACTION_ADDED event at the same user. */
const reactionEventLatency = new Trend("ws_reaction_event_latency", true);
const notesCreated = new Counter("ws_notes_created");
const reactionsCreated = new Counter("ws_reactions_created");
const noteEventsReceived = new Counter("ws_note_events_received");
/** Notes that were created while a user was connected but did not arrive on its websocket until the end of the test. */
const notesMissed = new Counter("ws_notes_missed");
/** Reactions of a user for which it did not receive the REACTION_ADDED event until the end of the test. */
const reactionsUnconfirmed = new Counter("ws_reactions_unconfirmed");
/** Messages with the content `null`, sent when the server fails to filter an event. */
const nullMessages = new Counter("ws_null_messages");
/**
 * Delay of the timers of the virtual users. A high value means the load generator itself is
 * overloaded and the measured latencies are not caused by the server alone.
 */
const clientLag = new Trend("ws_client_lag", true);
const connects = new Counter("ws_connects");
/** Websockets that were closed by the server, tagged with the close code. */
const serverCloses = new Counter("ws_server_closes");
const socketErrors = new Counter("ws_errors");
const actionErrors = new Counter("ws_action_errors");

export const options: Options = {
	blockHostnames: ["scrumlr.io"],
	userAgent: "scrumlrLoadTests",
	insecureSkipTLSVerify: true,
	setupTimeout: "60s",
	scenarios: {
		board: {
			executor: "per-vu-iterations",
			vus: VUS,
			iterations: 1,
			maxDuration: `${RAMP_UP + DURATION + GRACE_PERIOD + 60}s`,
		},
	},
	thresholds: {
		ws_note_event_latency: ["p(95)<1000"],
		ws_reaction_event_latency: ["p(95)<1000"],
		ws_notes_missed: ["count==0"],
		ws_reactions_unconfirmed: ["count==0"],
		ws_null_messages: ["count==0"],
		ws_server_closes: ["count==0"],
	},
};

interface SetupData {
	boardId: string;
	columnIds: string[];
	ownerToken: string;
}

interface ServerEvent {
	type: string;
	data: unknown;
}

const JSON_HEADERS = { "Content-Type": "application/json" };

function apiUrl(path: string): string {
	const baseUrl = BASE_URL.endsWith("/") ? BASE_URL.slice(0, -1) : BASE_URL;
	return `${baseUrl}${path}`;
}

function websocketUrl(boardId: string): string {
	return apiUrl(`/boards/${boardId}`).replace(/^http/, "ws");
}

/** Returns the creation time encoded in the text of a note of this test. */
function noteCreatedAt(note: Note): number | null {
	const parts = note.text.split("|");
	if (parts.length !== 4 || parts[0] !== NOTE_PREFIX) {
		return null;
	}
	return Number(parts[3]);
}

export function setup(): SetupData {
	const jar = new http.CookieJar();

	const [owner, loginResponse] = new AuthClient().loginAnonymous({ name: "ws-load-owner" }, jar);
	if (owner === null || loginResponse.status !== 201) {
		fail(`unable to log in the board owner: status ${loginResponse.status}`);
	}

	const createBoardRequest: CreateBoardRequest = {
		name: `ws-load-${Date.now()}`,
		accessPolicy: "PUBLIC",
		columns: [
			{ name: "First", index: 0, color: "backlog-blue", visible: true },
			{ name: "Second", index: 1, color: "online-orange", visible: true },
			{ name: "Third", index: 2, color: "goal-green", visible: true },
		],
	};

	const [board, boardResponse] = new BoardClient().createBoard(createBoardRequest, jar);
	if (board === null || boardResponse.status !== 201) {
		fail(`unable to create the board: status ${boardResponse.status}`);
	}

	const [columns] = new ColumnClient().getColumns(board.id, jar);
	if (columns === null || columns.length === 0) {
		fail("unable to get the columns of the board");
	}

	console.info(`running websocket load test with ${VUS} users on board ${board.id}`);

	return {
		boardId: board.id,
		columnIds: columns.map((column) => column.id),
		ownerToken: jar.cookiesForURL(apiUrl("/"))["jwt"][0],
	};
}

export function teardown(data: SetupData) {
	if (__ENV.KEEP_BOARD) {
		return;
	}

	const jar = new http.CookieJar();
	jar.set(apiUrl("/"), "jwt", data.ownerToken);
	new BoardClient().deleteBoard(data.boardId, jar);
}

/**
 * Joins the board. Joining is rate limited per client address (`SCRUMLR_JOIN_RATE_LIMIT`),
 * so the request is repeated until the limit allows it.
 */
function joinBoard(boardId: string, jar: http.CookieJar): boolean {
	const boardClient = new BoardClient();

	for (let attempt = 0; attempt < 60; attempt++) {
		const response = boardClient.joinBoard(boardId, {}, jar);
		if (response.status !== 429) {
			return check(response, { "joined board": (r) => r.status === 201 });
		}
		sleep(1 + Math.random() * 4);
	}

	return check(null, { "joined board": () => false });
}

export default function websocketLoad(data: SetupData) {
	const vu = exec.vu.idInTest;
	const jar = http.cookieJar();
	const requestParams = { headers: JSON_HEADERS, jar };

	// all users start at the same time, so the end of the test is the same for every user
	const actionsEndAt = Date.now() + (RAMP_UP + DURATION) * 1000;

	// distribute the joins of the users over the ramp up
	sleep(((vu - 1) / VUS) * RAMP_UP);

	const [user, loginResponse] = new AuthClient().loginAnonymous({ name: `ws-load-${vu}` }, jar);
	if (!check(loginResponse, { "logged in": (r) => r.status === 201 }) || user === null) {
		return;
	}

	if (!joinBoard(data.boardId, jar)) {
		return;
	}

	let socket: WebSocket | null = null;
	let finished = false;
	// time since which this user is expected to receive every event of the board
	let readyAt: number | null = null;
	let noteSequence = 0;
	const seenNotes = new Set<string>();
	const reactedNotes = new Set<string>();
	const pendingReactions = new Map<string, number>();

	const getNotes = async (): Promise<Note[]> => {
		const response = await http.asyncRequest("GET", apiUrl(`/boards/${data.boardId}/notes`), null, {
			...requestParams,
			tags: { name: "GET /boards/{id}/notes" },
		});
		if (response.status !== 200) {
			actionErrors.add(1, { action: "get_notes" });
			return [];
		}
		return (response.json() as unknown as Note[]) ?? [];
	};

	const onNotesUpdated = (notes: Note[]) => {
		const now = Date.now();
		for (const note of notes) {
			if (seenNotes.has(note.id)) {
				continue;
			}
			seenNotes.add(note.id);

			const createdAt = noteCreatedAt(note);
			if (createdAt !== null && readyAt !== null && createdAt >= readyAt) {
				noteEventLatency.add(now - createdAt);
				noteEventsReceived.add(1);
			}
		}
	};

	const onReactionAdded = (reaction: Reaction) => {
		const sentAt = pendingReactions.get(reaction.note);
		if (reaction.user === user.id && sentAt !== undefined) {
			reactionEventLatency.add(Date.now() - sentAt);
			pendingReactions.delete(reaction.note);
		}
	};

	const onMessage = async (raw: string) => {
		const message = JSON.parse(raw) as ServerEvent | null;
		if (message === null) {
			nullMessages.add(1);
			return;
		}

		switch (message.type) {
			case "INIT": {
				// like the frontend, load the current state after the websocket is connected.
				// Notes that were created while the user was not connected are not expected as events.
				for (const note of await getNotes()) {
					seenNotes.add(note.id);
				}
				if (readyAt === null) {
					readyAt = Date.now();
				}
				break;
			}
			case "NOTES_UPDATED":
				onNotesUpdated((message.data as Note[]) ?? []);
				break;
			case "REACTION_ADDED":
				onReactionAdded(message.data as Reaction);
				break;
			default:
				break;
		}
	};

	const connect = () => {
		const ws = new WebSocket(websocketUrl(data.boardId), null, { jar });
		socket = ws;

		ws.onopen = () => {
			connects.add(1);
		};

		ws.onmessage = (event) => {
			onMessage(event?.data as string).catch((err) => {
				console.error(`failed to handle message: ${err}`);
				socketErrors.add(1);
			});
		};

		ws.onerror = () => {
			socketErrors.add(1);
		};

		// the type definition of k6 lacks the close event
		const onClose = (event?: { code?: number }) => {
			if (finished) {
				return;
			}

			// the websocket was not closed by this user
			const code = event?.code;
			serverCloses.add(1, { code: String(code ?? "unknown") });

			if (code === undefined || !NORMAL_CLOSE_CODES.includes(code)) {
				setTimeout(connect, RECONNECT_DELAY * 1000);
			}
		};
		ws.onclose = onClose as () => void;
	};

	const createNote = async () => {
		const column = data.columnIds[Math.floor(Math.random() * data.columnIds.length)];
		const text = [NOTE_PREFIX, vu, noteSequence++, Date.now()].join("|");

		const response = await http.asyncRequest(
			"POST",
			apiUrl(`/boards/${data.boardId}/notes`),
			JSON.stringify({ column, text }),
			{ ...requestParams, tags: { name: "POST /boards/{id}/notes" } },
		);

		if (response.status === 201) {
			notesCreated.add(1);
		} else {
			actionErrors.add(1, { action: "create_note" });
		}
	};

	const createReaction = async () => {
		const candidates = [...seenNotes].filter((id) => !reactedNotes.has(id));
		if (candidates.length === 0) {
			return createNote();
		}

		const note = candidates[Math.floor(Math.random() * candidates.length)];
		const reactionType = REACTION_TYPES[Math.floor(Math.random() * REACTION_TYPES.length)];
		reactedNotes.add(note);
		pendingReactions.set(note, Date.now());

		const response = await http.asyncRequest(
			"POST",
			apiUrl(`/boards/${data.boardId}/reactions`),
			JSON.stringify({ note, reactionType }),
			{ ...requestParams, tags: { name: "POST /boards/{id}/reactions" } },
		);

		if (response.status === 201) {
			reactionsCreated.add(1);
		} else {
			pendingReactions.delete(note);
			actionErrors.add(1, { action: "create_reaction" });
		}
	};

	const finish = async () => {
		// every note that was created while this user was ready has to be received as an event
		let missed = 0;
		for (const note of await getNotes()) {
			const createdAt = noteCreatedAt(note);
			if (createdAt !== null && readyAt !== null && createdAt >= readyAt && !seenNotes.has(note.id)) {
				missed++;
			}
		}
		notesMissed.add(missed);
		reactionsUnconfirmed.add(pendingReactions.size);

		finished = true;
		socket?.close();
	};

	let nextActionAt = 0;

	const act = () => {
		clientLag.add(Math.max(0, Date.now() - nextActionAt));

		if (Date.now() >= actionsEndAt) {
			setTimeout(() => {
				finish().catch((err) => {
					console.error(`failed to finish: ${err}`);
					finished = true;
					socket?.close();
				});
			}, GRACE_PERIOD * 1000);
			return;
		}

		// actions are only measured once the user receives the events of the board
		if (readyAt !== null) {
			const action = Math.random() < REACTION_RATIO ? createReaction : createNote;
			action().catch((err) => {
				console.error(`action failed: ${err}`);
				actionErrors.add(1, { action: "exception" });
			});
		}

		scheduleAction((0.5 + Math.random()) * ACTION_INTERVAL * 1000);
	};

	const scheduleAction = (delay: number) => {
		nextActionAt = Date.now() + delay;
		setTimeout(act, delay);
	};

	connect();
	scheduleAction(Math.random() * ACTION_INTERVAL * 1000);
}
