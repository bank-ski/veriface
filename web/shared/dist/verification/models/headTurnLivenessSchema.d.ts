import { z } from 'zod';
export declare const AnalysisFrameSchema: z.ZodObject<{
    /** Base64-encoded JPEG frame (~20-50KB each) */
    frame_base64: z.ZodString;
    /** Capture timestamp (performance.now()) */
    timestamp: z.ZodNumber;
    /** Challenge phase; turn_peak may repeat for bounded candidate sampling. */
    phase: z.ZodEnum<["turn1_start", "turn1_peak", "turn1_return", "turn_start", "turn_peak", "turn_return"]>;
    /** RGB value (legacy -- optional, not required for head-turn) */
    color_rgb: z.ZodOptional<z.ZodTuple<[z.ZodNumber, z.ZodNumber, z.ZodNumber], null>>;
}, "strip", z.ZodTypeAny, {
    frame_base64: string;
    timestamp: number;
    phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
    color_rgb?: [number, number, number] | undefined;
}, {
    frame_base64: string;
    timestamp: number;
    phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
    color_rgb?: [number, number, number] | undefined;
}>;
export type AnalysisFrame = z.infer<typeof AnalysisFrameSchema>;
export declare const HeadTurnLivenessMetadataSchema: z.ZodObject<{
    /** Challenge type -- head-turn with timed frame capture */
    challenge_type: z.ZodLiteral<"head_turn">;
    /** Direction the user was asked to turn their head */
    challenge_direction: z.ZodEnum<["left", "right"]>;
    /** Analysis frames captured during the challenge (5-12 frames) */
    frames: z.ZodArray<z.ZodObject<{
        /** Base64-encoded JPEG frame (~20-50KB each) */
        frame_base64: z.ZodString;
        /** Capture timestamp (performance.now()) */
        timestamp: z.ZodNumber;
        /** Challenge phase; turn_peak may repeat for bounded candidate sampling. */
        phase: z.ZodEnum<["turn1_start", "turn1_peak", "turn1_return", "turn_start", "turn_peak", "turn_return"]>;
        /** RGB value (legacy -- optional, not required for head-turn) */
        color_rgb: z.ZodOptional<z.ZodTuple<[z.ZodNumber, z.ZodNumber, z.ZodNumber], null>>;
    }, "strip", z.ZodTypeAny, {
        frame_base64: string;
        timestamp: number;
        phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
        color_rgb?: [number, number, number] | undefined;
    }, {
        frame_base64: string;
        timestamp: number;
        phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
        color_rgb?: [number, number, number] | undefined;
    }>, "many">;
    /** Legacy color sequence -- optional, clients can omit */
    color_sequence: z.ZodDefault<z.ZodOptional<z.ZodArray<z.ZodTuple<[z.ZodNumber, z.ZodNumber, z.ZodNumber], null>, "many">>>;
    /** Challenge start timestamp (ms) */
    start_timestamp: z.ZodNumber;
    /** Challenge end timestamp (ms) */
    end_timestamp: z.ZodNumber;
    /** Viewport dimensions for context */
    screen_width: z.ZodOptional<z.ZodNumber>;
    screen_height: z.ZodOptional<z.ZodNumber>;
    /** Virtual camera detection result from client */
    virtual_camera_check: z.ZodOptional<z.ZodObject<{
        label: z.ZodString;
        suspected_virtual: z.ZodBoolean;
    }, "strip", z.ZodTypeAny, {
        label: string;
        suspected_virtual: boolean;
    }, {
        label: string;
        suspected_virtual: boolean;
    }>>;
}, "strip", z.ZodTypeAny, {
    challenge_type: "head_turn";
    challenge_direction: "left" | "right";
    frames: {
        frame_base64: string;
        timestamp: number;
        phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
        color_rgb?: [number, number, number] | undefined;
    }[];
    color_sequence: [number, number, number][];
    start_timestamp: number;
    end_timestamp: number;
    screen_width?: number | undefined;
    screen_height?: number | undefined;
    virtual_camera_check?: {
        label: string;
        suspected_virtual: boolean;
    } | undefined;
}, {
    challenge_type: "head_turn";
    challenge_direction: "left" | "right";
    frames: {
        frame_base64: string;
        timestamp: number;
        phase: "turn1_start" | "turn1_peak" | "turn1_return" | "turn_start" | "turn_peak" | "turn_return";
        color_rgb?: [number, number, number] | undefined;
    }[];
    start_timestamp: number;
    end_timestamp: number;
    color_sequence?: [number, number, number][] | undefined;
    screen_width?: number | undefined;
    screen_height?: number | undefined;
    virtual_camera_check?: {
        label: string;
        suspected_virtual: boolean;
    } | undefined;
}>;
export type HeadTurnLivenessMetadata = z.infer<typeof HeadTurnLivenessMetadataSchema>;
