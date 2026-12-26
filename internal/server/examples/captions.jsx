// Inside one script, pass a CompItem and a factory creating one NEW text layer.
// aeCaptions(comp, [[0,25,"First"], [25,50,"Next"]], function (text) {
//     return comp.layers.addText(text); // or return aeBoxText(comp, text, box, 60);
// });
// Cues use zero-based [first frame, exclusive end, text]. Gaps are allowed.
function aeCaptions(comp, cues, makeText) {
    if (!(comp instanceof CompItem) || !(cues instanceof Array) || !cues.length ||
            typeof makeText !== "function") {
        throw new Error("Supply a composition, non-empty cue list and text factory.");
    }
    function frame(n) {
        return typeof n === "number" && isFinite(n) && n === Math.floor(n);
    }
    var step = comp.frameDuration, end = 0, i, cue;
    // Validate the entire batch before the first layer is added.
    for (i = 0; i < cues.length; ++i) {
        cue = cues[i];
        if (!(cue instanceof Array) || cue.length !== 3 ||
                !frame(cue[0]) || !frame(cue[1]) || cue[0] < end || cue[1] <= cue[0] ||
                cue[1] * step > comp.duration + 0.000001 ||
                typeof cue[2] !== "string" || !/\S/.test(cue[2])) {
            throw new Error("Check text, order and frame range of cue " + (i + 1));
        }
        end = cue[1];
    }
    var layers = [];
    for (i = 0; i < cues.length; ++i) {
        cue = cues[i];
        var count = comp.numLayers;
        var layer = makeText(cue[2].replace(/\r\n|\n/g, "\r"));
        if (!(layer instanceof TextLayer) || layer.containingComp !== comp ||
                comp.numLayers !== count + 1 || layer.index !== 1) {
            throw new Error("The factory must add one new text layer at the top.");
        }
        layer.startTime = cue[0] * step;
        layer.inPoint = cue[0] * step;
        layer.outPoint = cue[1] * step;
        layers.push(layer);
    }
    return layers; // In cue order, independent of stack order.
}
