const { findStarModules, executeStarFile, deleteFile } = require('./helper');
const express = require('express');
const app = express();
const port = 3000;
const fs = require('fs');
const sharp = require('sharp');

app.use(express.json());

let starModules = findStarModules('star_modules');
const outputLocation = '/usr/src/app/output/res.gif';
const outputSpritesheetLocation = '/usr/src/app/output/res.webp';

let currentIndex = 0;

app.get('/', async (req, res) => {

    try {
        await executeNextStarFile();
    
        res.setHeader('Content-Type', 'image/gif');
        const stream = fs.createReadStream(outputLocation);
        await stream.pipe(res);
    
        stream.on('end', () => {
            deleteFile(outputLocation);
        });
    }
    catch (err) {
        console.log('error in get gif', err);
    }

});

app.get('/spritesheet', async (req, res) => {

    await executeNextStarFile();

    const originalGif = sharp(outputLocation, {animated: true});

    await originalGif
        .metadata()
        .then(async function(metadata) {

            console.log('metadata', metadata);

            const spriteSheet = sharp({
                create: {
                    width: metadata.width,
                    height: metadata.height,
                    channels: metadata.channels,
                    background: metadata.background,
                }
            });

            const originalGifBuffer = await originalGif.toBuffer();
            const imagesToComposite = [];
            let yPosition = 0;
            for (let i = 0; i < metadata.pages; i++) {
                try {
                    const buffer = await sharp(originalGifBuffer, {pages: 1, page: i})
                        .toBuffer();
                    imagesToComposite.push({ input: buffer, top: yPosition, left: 0 });
                    yPosition += metadata.pageHeight || metadata.height;
                } catch (frameError) {
                    console.error(`Error processing frame ${i}:`, frameError);
                }
            }
            await spriteSheet
                .composite(imagesToComposite)
                //.webp({ 
                //    lossless:true,
                //    //effort: 6 
                //})
                .toFile(outputSpritesheetLocation);

            res.setHeader('Content-Type', 'image/gif');
            const stream = fs.createReadStream(outputSpritesheetLocation);
            await stream.pipe(res);
        
            stream.on('end', () => {
                deleteFile(outputSpritesheetLocation);
                deleteFile(outputLocation);
            });
        });

    
});

app.get('/rescan', (req, res) => {
    starModules = findStarModules('star_modules');
    currentIndex = 0;
    console.log(`star_modules rescan completed`);
    return res.status(200).end();
});

app.listen(port, () => {
    console.log(`Example app listening at http://localhost:${port}`);
});

async function executeNextStarFile() {
    if (starModules.length === 0) {
        console.log('no star modules available to run');
        return res.status(204).end();
    }

    let successful = false;
    let startPoint = currentIndex;

    while (!successful) {
        const currentStarModule = starModules[currentIndex];

        try {
            await executeStarFile(currentStarModule, outputLocation);
        
            successful = true;
        }
        catch (err) {
            console.log(currentStarModule, err);
            starModules.splice(currentIndex, 1);

            // If currentIndex is now out of range, reset it to 0
            if (currentIndex >= starModules.length) {
                currentIndex = 0;
            }
        }
    
        currentIndex = (currentIndex + 1) % starModules.length;

        if (currentIndex == startPoint)
            break;
    }

    return successful;
}